//! Prometheus HTTP API client (instant + range queries).

use std::collections::HashMap;

use anyhow::{anyhow, Context, Result};
use reqwest::blocking::Client;
use serde::Deserialize;

#[derive(Debug, Clone)]
pub struct Sample {
    pub labels: HashMap<String, String>,
    pub value: f64,
}

impl Sample {
    pub fn label(&self, key: &str) -> Option<&str> {
        self.labels.get(key).map(String::as_str)
    }

    pub fn instance(&self) -> Option<&str> {
        self.label("instance")
    }
}

#[derive(Debug, Clone)]
pub struct RangeSeries {
    pub labels: HashMap<String, String>,
    /// (unix_timestamp_secs, value)
    pub points: Vec<(f64, f64)>,
}

impl RangeSeries {
    pub fn label(&self, key: &str) -> Option<&str> {
        self.labels.get(key).map(String::as_str)
    }

    pub fn last_value(&self) -> Option<f64> {
        self.points.last().map(|(_, v)| *v)
    }
}

pub struct PromClient {
    base_url: String,
    client: Client,
}

impl PromClient {
    pub fn new(base_url: impl Into<String>) -> Result<Self> {
        let base_url = base_url.into().trim_end_matches('/').to_string();
        let client = Client::builder()
            .timeout(std::time::Duration::from_secs(15))
            .build()
            .context("build HTTP client")?;
        Ok(Self { base_url, client })
    }

    pub fn query(&self, expr: &str) -> Result<Vec<Sample>> {
        let url = format!("{}/api/v1/query", self.base_url);
        let resp = self
            .client
            .get(&url)
            .query(&[("query", expr)])
            .send()
            .with_context(|| format!("GET {url}"))?
            .error_for_status()
            .with_context(|| format!("Prometheus returned error for query: {expr}"))?;

        let body: QueryResponse = resp.json().context("decode Prometheus JSON")?;
        if body.status != "success" {
            let msg = body.error.unwrap_or_else(|| "unknown error".into());
            return Err(anyhow!("Prometheus query failed: {msg}"));
        }

        let data = body.data.ok_or_else(|| anyhow!("missing data in response"))?;
        let mut samples = Vec::with_capacity(data.result.len());
        for r in data.result {
            let value = parse_scalar(&r.value)?;
            samples.push(Sample {
                labels: r.metric,
                value,
            });
        }
        Ok(samples)
    }

    pub fn query_range(
        &self,
        expr: &str,
        start: f64,
        end: f64,
        step: &str,
    ) -> Result<Vec<RangeSeries>> {
        let url = format!("{}/api/v1/query_range", self.base_url);
        let resp = self
            .client
            .get(&url)
            .query(&[
                ("query", expr),
                ("start", &format!("{start:.3}")),
                ("end", &format!("{end:.3}")),
                ("step", step),
            ])
            .send()
            .with_context(|| format!("GET {url}"))?
            .error_for_status()
            .with_context(|| format!("Prometheus returned error for query_range: {expr}"))?;

        let body: RangeResponse = resp.json().context("decode Prometheus range JSON")?;
        if body.status != "success" {
            let msg = body.error.unwrap_or_else(|| "unknown error".into());
            return Err(anyhow!("Prometheus query_range failed: {msg}"));
        }

        let data = body.data.ok_or_else(|| anyhow!("missing data in response"))?;
        let mut series = Vec::with_capacity(data.result.len());
        for r in data.result {
            let mut points = Vec::with_capacity(r.values.len());
            for pair in r.values {
                let (ts, val) = parse_pair(&pair)?;
                points.push((ts, val));
            }
            series.push(RangeSeries {
                labels: r.metric,
                points,
            });
        }
        Ok(series)
    }
}

fn parse_scalar(v: &[serde_json::Value]) -> Result<f64> {
    let s = v
        .get(1)
        .and_then(|x| x.as_str())
        .ok_or_else(|| anyhow!("malformed sample value"))?;
    s.parse::<f64>()
        .with_context(|| format!("parse sample value `{s}`"))
}

fn parse_pair(v: &[serde_json::Value]) -> Result<(f64, f64)> {
    let ts = v
        .first()
        .and_then(|x| x.as_f64())
        .ok_or_else(|| anyhow!("malformed range timestamp"))?;
    let val = parse_scalar(v)?;
    Ok((ts, val))
}

#[derive(Debug, Deserialize)]
struct QueryResponse {
    status: String,
    data: Option<QueryData>,
    error: Option<String>,
}

#[derive(Debug, Deserialize)]
struct QueryData {
    result: Vec<QueryResult>,
}

#[derive(Debug, Deserialize)]
struct QueryResult {
    metric: HashMap<String, String>,
    value: Vec<serde_json::Value>,
}

#[derive(Debug, Deserialize)]
struct RangeResponse {
    status: String,
    data: Option<RangeData>,
    error: Option<String>,
}

#[derive(Debug, Deserialize)]
struct RangeData {
    result: Vec<RangeResult>,
}

#[derive(Debug, Deserialize)]
struct RangeResult {
    metric: HashMap<String, String>,
    values: Vec<Vec<serde_json::Value>>,
}
