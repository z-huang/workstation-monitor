//! Human-readable formatting helpers.

pub fn bytes(n: f64) -> String {
    const UNITS: [&str; 5] = ["B", "KiB", "MiB", "GiB", "TiB"];
    let mut v = n.max(0.0);
    let mut i = 0usize;
    while v >= 1024.0 && i + 1 < UNITS.len() {
        v /= 1024.0;
        i += 1;
    }
    if i == 0 {
        format!("{:.0} {}", v, UNITS[i])
    } else if v >= 100.0 {
        format!("{:.0} {}", v, UNITS[i])
    } else if v >= 10.0 {
        format!("{:.1} {}", v, UNITS[i])
    } else {
        format!("{:.2} {}", v, UNITS[i])
    }
}

/// Axis tick label: always an integer magnitude (e.g. `80 GiB`, `0 B`).
pub fn bytes_axis(n: f64) -> String {
    const UNITS: [&str; 5] = ["B", "KiB", "MiB", "GiB", "TiB"];
    let mut v = n.max(0.0);
    let mut i = 0usize;
    while v >= 1024.0 && i + 1 < UNITS.len() {
        v /= 1024.0;
        i += 1;
    }
    format!("{:.0} {}", v.round(), UNITS[i])
}

/// Round `v` up to a clean axis bound so tick labels stay integers.
pub fn nice_ceil(v: f64) -> f64 {
    if v <= 0.0 {
        return 1.0;
    }
    let exp = v.log10().floor();
    let base = 10f64.powf(exp);
    let frac = v / base;
    const STEPS: [f64; 11] = [1.0, 1.2, 1.5, 2.0, 2.5, 3.0, 4.0, 5.0, 6.0, 8.0, 10.0];
    let nice = STEPS
        .iter()
        .copied()
        .find(|&s| frac <= s + f64::EPSILON)
        .unwrap_or(10.0);
    (nice * base).round()
}

/// Nice upper bound for byte charts: ceil in the dominant unit, keep half-tick integer.
pub fn nice_bytes_ceil(bytes: f64) -> f64 {
    const KIB: f64 = 1024.0;
    let mut v = bytes.max(0.0);
    let mut scale = 1.0;
    while v >= KIB && scale < KIB.powi(4) {
        v /= KIB;
        scale *= KIB;
    }
    let nice = nice_ceil(v);
    // Prefer even magnitudes so mid-tick (nice/2) is also an integer.
    let nice = if nice >= 2.0 && ((nice as i64) % 2 != 0) {
        nice_ceil(nice + nice * 0.01)
    } else {
        nice
    };
    nice * scale
}

pub fn uptime(seconds: f64) -> String {
    let secs = seconds.max(0.0) as u64;
    let days = secs / 86_400;
    let hours = (secs % 86_400) / 3_600;
    let mins = (secs % 3_600) / 60;
    if days > 0 {
        format!("{days}d {hours}h")
    } else if hours > 0 {
        format!("{hours}h {mins}m")
    } else {
        format!("{mins}m")
    }
}

pub fn percent_int(v: f64) -> String {
    format!("{:.0}%", v.clamp(0.0, 100.0))
}

pub fn cpu_percent(v: f64) -> String {
    format!("{:.0}%", v.max(0.0))
}

pub fn rate(bytes_per_sec: f64) -> String {
    format!("{}/s", bytes(bytes_per_sec))
}

pub fn load(v: f64) -> String {
    format!("{v:.2}")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn bytes_gib() {
        assert_eq!(bytes(67.6 * 1024.0 * 1024.0 * 1024.0), "67.6 GiB");
    }

    #[test]
    fn bytes_axis_int() {
        assert_eq!(bytes_axis(80.0 * 1024.0 * 1024.0 * 1024.0), "80 GiB");
    }

    #[test]
    fn nice_ceil_steps() {
        assert_eq!(nice_ceil(55.6), 60.0);
        assert_eq!(nice_ceil(67.0), 80.0);
        assert_eq!(nice_ceil(3.2), 4.0);
        assert_eq!(nice_ceil(1500.0), 1500.0);
        assert_eq!(nice_ceil(2772.0), 3000.0);
    }

    #[test]
    fn uptime_days() {
        assert_eq!(uptime(14.0 * 86_400.0 + 3.0 * 3_600.0), "14d 3h");
    }
}
