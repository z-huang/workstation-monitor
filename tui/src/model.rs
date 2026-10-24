//! Fleet snapshot: hosts + per-GPU memory bars.

use std::collections::{BTreeMap, HashMap};

use anyhow::Result;

use crate::prom::{PromClient, Sample};

#[derive(Debug, Clone)]
pub struct Host {
    pub instance: String,
    pub hostname: String,
    pub up: bool,
    pub cpu_percent: Option<f64>,
    pub mem_percent: Option<f64>,
    pub load_1: Option<f64>,
    pub cpu_count: Option<f64>,
    pub uptime_seconds: Option<f64>,
}

#[derive(Debug, Clone)]
pub struct Segment {
    pub user: String,
    pub bytes: f64,
}

#[derive(Debug, Clone)]
pub struct GpuBar {
    pub hostname: String,
    pub index: u32,
    pub total_bytes: f64,
    pub segments: Vec<Segment>,
    pub free_bytes: f64,
}

impl GpuBar {
    pub fn label(&self) -> String {
        format!("{}:{}", self.hostname, self.index)
    }
}

#[derive(Debug, Clone, Default)]
pub struct FleetSnapshot {
    pub hosts: Vec<Host>,
    pub gpus: Vec<GpuBar>,
    pub users: Vec<String>,
    pub max_gpu_total: f64,
    pub charts: UserCharts,
}

#[derive(Debug, Clone, Default)]
pub struct UserCharts {
    pub gpu_memory: Vec<UserSeries>,
    pub cpu: Vec<UserSeries>,
    pub memory: Vec<UserSeries>,
    /// X-axis span in seconds (usually 3600).
    pub range_secs: f64,
}

#[derive(Debug, Clone)]
pub struct UserSeries {
    pub user: String,
    /// Prometheus `instance` label (empty after aggregation for display).
    pub instance: String,
    /// Points with x in [0, range_secs] relative to window start.
    pub points: Vec<(f64, f64)>,
    pub last: f64,
}

/// GPU bar segment for processes hidden by the min-uid filter.
pub const OTHER_USER: &str = "other";
const CHART_RANGE_SECS: f64 = 3600.0;
const CHART_STEP: &str = "30s";

/// Build a PromQL label matcher string, e.g. `job="workstation",machine_type="workstation"`.
pub fn build_matcher(job: &str, selectors: &[(String, String)]) -> String {
    let mut parts = Vec::with_capacity(1 + selectors.len());
    parts.push(format!(r#"job="{}""#, escape_label(job)));
    for (k, v) in selectors {
        parts.push(format!(r#"{}="{}""#, k, escape_label(v)));
    }
    parts.join(",")
}

/// Parse `KEY=VALUE` pairs into label selectors. Values may contain `=`.
pub fn parse_selectors(raw: &[String]) -> Result<Vec<(String, String)>> {
    let mut out = Vec::with_capacity(raw.len());
    for item in raw {
        let item = item.trim();
        if item.is_empty() {
            continue;
        }
        let (key, value) = item.split_once('=').ok_or_else(|| {
            anyhow::anyhow!("invalid selector `{item}` (expected KEY=VALUE)")
        })?;
        let key = key.trim();
        let value = value.trim();
        if key.is_empty() {
            anyhow::bail!("invalid selector `{item}`: empty label name");
        }
        if !is_label_name(key) {
            anyhow::bail!(
                "invalid selector `{item}`: label name must match [a-zA-Z_][a-zA-Z0-9_]*"
            );
        }
        out.push((key.to_string(), value.to_string()));
    }
    Ok(out)
}

fn is_label_name(s: &str) -> bool {
    let mut chars = s.chars();
    match chars.next() {
        Some(c) if c.is_ascii_alphabetic() || c == '_' => {}
        _ => return false,
    }
    chars.all(|c| c.is_ascii_alphanumeric() || c == '_')
}

pub fn fetch_fleet(
    client: &PromClient,
    job: &str,
    selectors: &[(String, String)],
    min_uid: u32,
) -> Result<FleetSnapshot> {
    let m = build_matcher(job, selectors);

    let up = client.query(&format!(r#"up{{{m}}}"#))?;
    let host_info = client.query(&format!(r#"host_info{{{m}}}"#))?;
    let cpu = client.query(&format!(
        r#"avg by (instance) (cpu_usage_percent{{{m}}})"#
    ))?;
    let mem = client.query(&format!(r#"memory_used_percent{{{m}}}"#))?;
    let load = client.query(&format!(r#"load_1{{{m}}}"#))?;
    let cpu_count = client.query(&format!(r#"cpu_count{{{m}}}"#))?;
    let uptime = client.query(&format!(r#"host_uptime_seconds{{{m}}}"#))?;
    let gpu_total = client.query(&format!(r#"gpu_memory_total_bytes{{{m}}}"#))?;
    let mut gpu_users = client.query(&format!(
        r#"sum by (instance, index, user, uid) (gpu_process_memory_used_bytes{{{m}}})"#
    ))?;
    // Keep filtered users' memory as "other" so it isn't counted as free.
    for s in &mut gpu_users {
        if !uid_allowed(s.label("uid"), min_uid) {
            s.labels.insert("user".into(), OTHER_USER.into());
        }
    }

    let mut hostname_by_instance = hostname_map(&host_info);
    merge_hostname_samples(&mut hostname_by_instance, &up);
    merge_hostname_samples(&mut hostname_by_instance, &gpu_total);
    let hosts = merge_hosts(
        &up,
        &hostname_by_instance,
        &by_instance(&cpu),
        &by_instance(&mem),
        &by_instance(&load),
        &by_instance(&cpu_count),
        &by_instance(&uptime),
    );
    let (gpus, users, max_gpu_total) =
        merge_gpus(&gpu_total, &gpu_users, &hostname_by_instance);

    let charts = fetch_user_charts(client, &m, min_uid).unwrap_or_default();

    Ok(FleetSnapshot {
        hosts,
        gpus,
        users,
        max_gpu_total,
        charts,
    })
}

/// systemd `DynamicUser=` service accounts (e.g. earlyoom) and nobody/nfsnobody.
const SYSTEM_HIGH_UIDS: std::ops::RangeInclusive<u32> = 61184..=65535;

/// Whether a sample's `uid` label passes the min-uid filter (also hiding
/// high system uids). Samples without a numeric uid are kept.
fn uid_allowed(uid: Option<&str>, min_uid: u32) -> bool {
    uid.and_then(|u| u.parse::<u32>().ok())
        .is_none_or(|u| u >= min_uid && !SYSTEM_HIGH_UIDS.contains(&u))
}

fn fetch_user_charts(client: &PromClient, matcher: &str, min_uid: u32) -> Result<UserCharts> {
    let end = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_secs_f64())
        .unwrap_or(0.0);
    let start = end - CHART_RANGE_SECS;

    // Keep instance so the TUI can filter charts by selected hosts.
    let gpu_expr = format!(
        r#"sum by (user, uid, instance) (gpu_user_memory_used_bytes{{{matcher}}})"#
    );
    let cpu_expr = format!(
        r#"sum by (user, uid, instance) (user_cpu_percent{{{matcher}}})"#
    );
    let mem_expr = format!(
        r#"sum by (user, uid, instance) (user_memory_used_bytes{{{matcher}}})"#
    );

    let gpu_memory = client
        .query_range(&gpu_expr, start, end, CHART_STEP)
        .map(|s| host_user_series(s, start, min_uid))
        .unwrap_or_default();
    let cpu = client
        .query_range(&cpu_expr, start, end, CHART_STEP)
        .map(|s| host_user_series(s, start, min_uid))
        .unwrap_or_default();
    let memory = client
        .query_range(&mem_expr, start, end, CHART_STEP)
        .map(|s| host_user_series(s, start, min_uid))
        .unwrap_or_default();

    Ok(UserCharts {
        gpu_memory,
        cpu,
        memory,
        range_secs: CHART_RANGE_SECS,
    })
}

/// Host-level history for the detail page. Points use the same x convention
/// as [`UserSeries`]: seconds since the window start.
#[derive(Debug, Clone, Default)]
pub struct HostDetail {
    pub instance: String,
    pub cpu_percent: Vec<(f64, f64)>,
    pub load_1: Vec<(f64, f64)>,
    pub cpu_count: Option<f64>,
    pub mem_used: Vec<(f64, f64)>,
    pub mem_total: Option<f64>,
    pub swap_used: Vec<(f64, f64)>,
    pub swap_total: Option<f64>,
    /// Bytes/s summed over physical NICs.
    pub net_rx: Vec<(f64, f64)>,
    pub net_tx: Vec<(f64, f64)>,
    pub range_secs: f64,
}

/// Physical NIC names. Bridges, VLANs, tunnels and veths carry traffic that is
/// already counted on one of these, so summing them would double count.
const PHYSICAL_IFACES: &str = "(en|eth|wl|ib).*";

pub fn fetch_host_detail(
    client: &PromClient,
    job: &str,
    selectors: &[(String, String)],
    instance: &str,
) -> Result<HostDetail> {
    let m = format!(
        r#"{},instance="{}""#,
        build_matcher(job, selectors),
        escape_label(instance)
    );
    let end = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_secs_f64())
        .unwrap_or(0.0);
    let start = end - CHART_RANGE_SECS;
    let range = |expr: String| -> Result<Vec<(f64, f64)>> {
        let series = client.query_range(&expr, start, end, CHART_STEP)?;
        Ok(series
            .into_iter()
            .next()
            .map(|s| {
                s.points
                    .into_iter()
                    .map(|(ts, v)| ((ts - start).max(0.0), v))
                    .collect()
            })
            .unwrap_or_default())
    };
    let latest = |expr: String| -> Result<Option<f64>> {
        Ok(client.query(&expr)?.first().map(|s| s.value))
    };
    let net = format!(r#"{m},interface=~"{PHYSICAL_IFACES}""#);

    Ok(HostDetail {
        instance: instance.to_string(),
        cpu_percent: range(format!("avg(cpu_usage_percent{{{m}}})"))?,
        load_1: range(format!("max(load_1{{{m}}})"))?,
        cpu_count: latest(format!("max(cpu_count{{{m}}})"))?,
        mem_used: range(format!("max(memory_used_bytes{{{m}}})"))?,
        mem_total: latest(format!("max(memory_total_bytes{{{m}}})"))?,
        swap_used: range(format!("max(swap_used_bytes{{{m}}})"))?,
        swap_total: latest(format!("max(swap_total_bytes{{{m}}})"))?,
        net_rx: range(format!("sum(rate(network_receive_bytes_total{{{net}}}[2m]))"))?,
        net_tx: range(format!("sum(rate(network_transmit_bytes_total{{{net}}}[2m]))"))?,
        range_secs: CHART_RANGE_SECS,
    })
}

fn host_user_series(
    raw: Vec<crate::prom::RangeSeries>,
    start: f64,
    min_uid: u32,
) -> Vec<UserSeries> {
    raw.into_iter()
        .filter(|s| uid_allowed(s.label("uid"), min_uid))
        .filter_map(|s| {
            let user = s.label("user")?.to_string();
            if user.is_empty() || user == "root" {
                return None;
            }
            let instance = s
                .label("instance")
                .unwrap_or("")
                .to_string();
            let last = s.last_value().unwrap_or(0.0);
            if last <= 0.0 && s.points.iter().all(|(_, v)| *v <= 0.0) {
                return None;
            }
            let points: Vec<(f64, f64)> = s
                .points
                .into_iter()
                .map(|(ts, v)| ((ts - start).max(0.0), v))
                .collect();
            Some(UserSeries {
                user,
                instance,
                points,
                last,
            })
        })
        .collect()
}

/// Aggregate per-instance series by user, optionally restricting to `instances`.
/// Empty / None filter means all instances. Sorted by last value, descending.
pub fn aggregate_user_series(
    series: &[UserSeries],
    instances: Option<&std::collections::HashSet<String>>,
) -> Vec<UserSeries> {
    use std::collections::BTreeMap;

    let mut by_user: BTreeMap<String, BTreeMap<i64, f64>> = BTreeMap::new();
    for s in series {
        if let Some(allow) = instances {
            if !allow.contains(&s.instance) {
                continue;
            }
        }
        let buckets = by_user.entry(s.user.clone()).or_default();
        for (x, y) in &s.points {
            let key = (x * 1000.0).round() as i64;
            *buckets.entry(key).or_default() += *y;
        }
    }

    let mut out: Vec<UserSeries> = by_user
        .into_iter()
        .map(|(user, buckets)| {
            let points: Vec<(f64, f64)> = buckets
                .into_iter()
                .map(|(k, v)| (k as f64 / 1000.0, v))
                .collect();
            let last = points.last().map(|(_, v)| *v).unwrap_or(0.0);
            UserSeries {
                user,
                instance: String::new(),
                points,
                last,
            }
        })
        .filter(|s| s.last > 0.0 || s.points.iter().any(|(_, v)| *v > 0.0))
        .collect();

    out.sort_by(|a, b| b.last.partial_cmp(&a.last).unwrap_or(std::cmp::Ordering::Equal));
    out
}

fn escape_label(s: &str) -> String {
    s.replace('\\', r"\\").replace('"', r#"\""#)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn uid_filter_hides_system_accounts() {
        assert!(uid_allowed(Some("10088"), 10000));
        assert!(uid_allowed(None, 10000));
        assert!(!uid_allowed(Some("999"), 10000));
        assert!(!uid_allowed(Some("61876"), 10000)); // earlyoom (DynamicUser)
        assert!(!uid_allowed(Some("65534"), 10000)); // nobody
    }

    #[test]
    fn matcher_includes_extra_selectors() {
        let m = build_matcher(
            "workstation",
            &[("machine_type".into(), "workstation".into())],
        );
        assert_eq!(m, r#"job="workstation",machine_type="workstation""#);
    }

    #[test]
    fn parse_selector_allows_equals_in_value() {
        let parsed = parse_selectors(&["foo=a=b".into()]).unwrap();
        assert_eq!(parsed, vec![("foo".into(), "a=b".into())]);
    }

    #[test]
    fn parse_selector_rejects_bad_key() {
        assert!(parse_selectors(&["1bad=x".into()]).is_err());
        assert!(parse_selectors(&["noequals".into()]).is_err());
    }
}

fn hostname_map(samples: &[Sample]) -> HashMap<String, String> {
    let mut map = HashMap::new();
    for s in samples {
        let Some(instance) = s.instance() else { continue };
        let hostname = s
            .label("hostname")
            .or_else(|| s.label("exported_hostname"))
            .unwrap_or(instance)
            .to_string();
        map.insert(instance.to_string(), hostname);
    }
    map
}

fn merge_hostname_samples(map: &mut HashMap<String, String>, samples: &[Sample]) {
    for s in samples {
        let Some(instance) = s.instance() else { continue };
        if map.contains_key(instance) {
            continue;
        }
        if let Some(hostname) = s.label("hostname").or_else(|| s.label("exported_hostname")) {
            map.insert(instance.to_string(), hostname.to_string());
        }
    }
}


fn by_instance(samples: &[Sample]) -> HashMap<String, f64> {
    let mut map = HashMap::new();
    for s in samples {
        if let Some(instance) = s.instance() {
            map.insert(instance.to_string(), s.value);
        }
    }
    map
}

fn merge_hosts(
    up: &[Sample],
    hostnames: &HashMap<String, String>,
    cpu: &HashMap<String, f64>,
    mem: &HashMap<String, f64>,
    load: &HashMap<String, f64>,
    cpu_count: &HashMap<String, f64>,
    uptime: &HashMap<String, f64>,
) -> Vec<Host> {
    let mut by_inst: BTreeMap<String, Host> = BTreeMap::new();

    for s in up {
        let Some(instance) = s.instance() else { continue };
        let hostname = s
            .label("hostname")
            .map(str::to_string)
            .or_else(|| hostnames.get(instance).cloned())
            .unwrap_or_else(|| instance.to_string());
        by_inst.insert(
            instance.to_string(),
            Host {
                instance: instance.to_string(),
                hostname,
                up: s.value >= 1.0,
                cpu_percent: None,
                mem_percent: None,
                load_1: None,
                cpu_count: None,
                uptime_seconds: None,
            },
        );
    }

    // Include hosts only present in host_info (rare) so hostname map is complete.
    for (instance, hostname) in hostnames {
        by_inst.entry(instance.clone()).or_insert_with(|| Host {
            instance: instance.clone(),
            hostname: hostname.clone(),
            up: false,
            cpu_percent: None,
            mem_percent: None,
            load_1: None,
            cpu_count: None,
            uptime_seconds: None,
        });
    }

    for host in by_inst.values_mut() {
        host.cpu_percent = cpu.get(&host.instance).copied();
        host.mem_percent = mem.get(&host.instance).copied();
        host.load_1 = load.get(&host.instance).copied();
        host.cpu_count = cpu_count.get(&host.instance).copied();
        host.uptime_seconds = uptime.get(&host.instance).copied();
        if let Some(h) = hostnames.get(&host.instance) {
            host.hostname = h.clone();
        }
    }

    let mut hosts: Vec<Host> = by_inst.into_values().collect();
    hosts.sort_by(|a, b| a.hostname.cmp(&b.hostname));
    hosts
}

fn merge_gpus(
    totals: &[Sample],
    usage: &[Sample],
    hostnames: &HashMap<String, String>,
) -> (Vec<GpuBar>, Vec<String>, f64) {
    #[derive(Default)]
    struct Acc {
        total: f64,
        hostname: Option<String>,
        segments: BTreeMap<String, f64>,
    }

    let mut bars: BTreeMap<(String, u32), Acc> = BTreeMap::new();

    for s in totals {
        let Some(instance) = s.instance() else { continue };
        let Some(index) = parse_index(s) else { continue };
        let acc = bars.entry((instance.to_string(), index)).or_default();
        acc.total = s.value;
        if acc.hostname.is_none() {
            acc.hostname = s
                .label("hostname")
                .or_else(|| s.label("exported_hostname"))
                .map(str::to_string);
        }
    }

    for s in usage {
        let Some(instance) = s.instance() else { continue };
        let Some(index) = parse_index(s) else { continue };
        let user = s.label("user").unwrap_or("unknown").to_string();
        if s.value <= 0.0 {
            continue;
        }
        *bars
            .entry((instance.to_string(), index))
            .or_default()
            .segments
            .entry(user)
            .or_default() += s.value;
    }

    let mut user_set: BTreeMap<String, ()> = BTreeMap::new();
    let mut gpus = Vec::new();
    let mut max_total = 0.0_f64;

    for ((instance, index), acc) in bars {
        if acc.total <= 0.0 {
            continue;
        }
        max_total = max_total.max(acc.total);
        let hostname = acc
            .hostname
            .or_else(|| hostnames.get(&instance).cloned())
            .unwrap_or_else(|| instance.clone());
        let mut segments: Vec<Segment> = acc
            .segments
            .into_iter()
            .map(|(user, bytes)| {
                user_set.insert(user.clone(), ());
                Segment { user, bytes }
            })
            .collect();
        segments.sort_by(|a, b| b.bytes.partial_cmp(&a.bytes).unwrap_or(std::cmp::Ordering::Equal));
        let used: f64 = segments.iter().map(|s| s.bytes).sum();
        let free_bytes = (acc.total - used).max(0.0);
        gpus.push(GpuBar {
            hostname,
            index,
            total_bytes: acc.total,
            segments,
            free_bytes,
        });
    }

    gpus.sort_by(|a, b| {
        a.hostname
            .cmp(&b.hostname)
            .then_with(|| a.index.cmp(&b.index))
    });

    let users: Vec<String> = user_set.into_keys().collect();
    (gpus, users, max_total)
}

fn parse_index(s: &Sample) -> Option<u32> {
    s.label("index")?.parse().ok()
}
