//! fleet-tui: Hosts overview + GPU memory stacked bars via Prometheus.

mod format;
mod model;
mod prom;
mod ui;

use std::time::{Duration, Instant};

use anyhow::Result;
use crossterm::event::{
    self, DisableMouseCapture, EnableMouseCapture, Event, KeyCode, KeyEventKind, KeyModifiers,
    MouseButton, MouseEventKind,
};
use crossterm::execute;
use crossterm::terminal::{
    disable_raw_mode, enable_raw_mode, EnterAlternateScreen, LeaveAlternateScreen,
};
use ratatui::backend::CrosstermBackend;
use ratatui::Terminal;

use model::{fetch_fleet, fetch_host_detail, parse_selectors};
use prom::PromClient;
use ui::{draw, App, Focus, View, VisibleRows};

macro_rules! env_or {
    ($name:literal, $default:literal) => {
        match option_env!($name) {
            Some(v) => v,
            None => $default,
        }
    };
}

// Configuration is baked in at build time; override via env vars to `cargo build`, e.g.
// `FLEET_PROMETHEUS_URL=http://10.0.0.1:9090 FLEET_SELECTORS=machine_type=workstation cargo build --release`

/// Prometheus base URL (`FLEET_PROMETHEUS_URL`).
const PROMETHEUS_URL: &str = env_or!("FLEET_PROMETHEUS_URL", "http://localhost:9090");
/// Prometheus scrape job name (`FLEET_JOB`).
const JOB: &str = env_or!("FLEET_JOB", "workstation");
/// Extra PromQL label matchers, `KEY=VALUE,...` (`FLEET_SELECTORS`).
const SELECTORS: &str = env_or!("FLEET_SELECTORS", "");
/// Only show users with uid >= this value, hiding system accounts (`FLEET_MIN_UID`).
const MIN_UID: u32 = {
    let v = parse_u64(env_or!("FLEET_MIN_UID", "10000"));
    assert!(v <= u32::MAX as u64, "FLEET_MIN_UID out of range");
    v as u32
};
/// Refresh interval in seconds (`FLEET_REFRESH_SECS`).
const REFRESH_SECS: u64 = parse_u64(env_or!("FLEET_REFRESH_SECS", "5"));

/// Const decimal parser so a malformed build-time value fails the build.
const fn parse_u64(s: &str) -> u64 {
    let b = s.as_bytes();
    assert!(!b.is_empty(), "empty numeric build-time setting");
    let mut n: u64 = 0;
    let mut i = 0;
    while i < b.len() {
        assert!(b[i].is_ascii_digit(), "non-digit in numeric build-time setting");
        n = n * 10 + (b[i] - b'0') as u64;
        i += 1;
    }
    n
}

fn main() -> Result<()> {
    let selectors = resolve_selectors()?;
    let client = PromClient::new(PROMETHEUS_URL)?;
    let mut app = App::new(REFRESH_SECS);

    enable_raw_mode()?;
    let mut out = std::io::stdout();
    execute!(out, EnterAlternateScreen, EnableMouseCapture)?;
    let backend = CrosstermBackend::new(out);
    let mut terminal = Terminal::new(backend)?;

    let run_result = run_loop(&mut terminal, &client, &mut app, &selectors);

    disable_raw_mode()?;
    execute!(terminal.backend_mut(), DisableMouseCapture, LeaveAlternateScreen)?;
    run_result
}

fn resolve_selectors() -> Result<Vec<(String, String)>> {
    let raw: Vec<String> = SELECTORS
        .split(',')
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .map(str::to_string)
        .collect();
    parse_selectors(&raw)
}

fn run_loop(
    terminal: &mut Terminal<CrosstermBackend<std::io::Stdout>>,
    client: &PromClient,
    app: &mut App,
    selectors: &[(String, String)],
) -> Result<()> {
    let refresh = Duration::from_secs(REFRESH_SECS.max(1));
    let mut last_fetch = Instant::now()
        .checked_sub(refresh)
        .unwrap_or_else(Instant::now);
    let mut visible = VisibleRows::default();

    loop {
        if last_fetch.elapsed() >= refresh {
            refresh_all(client, app, selectors);
            app.reveal_hosts_cursor(visible.hosts);
            last_fetch = Instant::now();
        } else if app.detail_stale() {
            refresh_detail(client, app, selectors);
        }

        terminal.draw(|f| {
            visible = draw(f, app);
        })?;

        let wait = refresh.saturating_sub(last_fetch.elapsed());
        let poll = wait.min(Duration::from_millis(200));
        if !event::poll(poll)? {
            continue;
        }
        let key = match event::read()? {
            Event::Key(key) => key,
            Event::Mouse(m) => {
                if m.kind == MouseEventKind::Down(MouseButton::Left) {
                    if app.view == View::Fleet {
                        app.click(m.column, m.row, &visible);
                    }
                    continue;
                }
                if m.kind == MouseEventKind::Moved {
                    app.mouse = Some((m.column, m.row));
                    continue;
                }
                let delta = match m.kind {
                    MouseEventKind::ScrollUp => -1,
                    MouseEventKind::ScrollDown => 1,
                    _ => continue,
                };
                if let Some(pane) = visible.pane_at(m.column, m.row) {
                    app.scroll_pane(pane, delta, &visible);
                }
                continue;
            }
            _ => continue,
        };
        if key.kind != KeyEventKind::Press {
            continue;
        }
        match key.code {
            KeyCode::Char('q') => break,
            KeyCode::Char('c') if key.modifiers.contains(KeyModifiers::CONTROL) => break,
            _ if matches!(app.view, View::Host(_)) => match key.code {
                KeyCode::Esc | KeyCode::Backspace | KeyCode::Left | KeyCode::Char('h') => {
                    app.close_host_detail();
                }
                KeyCode::Up | KeyCode::Char('k') => app.step_host_detail(-1, visible.hosts),
                KeyCode::Down | KeyCode::Char('j') => app.step_host_detail(1, visible.hosts),
                _ => {}
            },
            KeyCode::Tab => app.cycle_focus(true),
            KeyCode::BackTab => app.cycle_focus(false),
            KeyCode::Enter => {
                if app.focus == Focus::Hosts {
                    app.open_host_detail();
                }
            }
            KeyCode::Char(' ') => {
                if app.focus == Focus::Hosts {
                    app.toggle_host_selection();
                }
            }
            KeyCode::Char('a') => {
                if app.focus == Focus::Hosts {
                    app.select_all_hosts();
                }
            }
            KeyCode::Up | KeyCode::Char('k') => app.scroll(-1, &visible),
            KeyCode::Down | KeyCode::Char('j') => app.scroll(1, &visible),
            KeyCode::PageUp => app.scroll(-10, &visible),
            KeyCode::PageDown => app.scroll(10, &visible),
            _ => {}
        }
    }
    Ok(())
}

fn refresh_all(client: &PromClient, app: &mut App, selectors: &[(String, String)]) {
    match fetch_fleet(client, JOB, selectors, MIN_UID) {
        Ok(snap) => app.apply_snapshot(snap),
        Err(e) => app.set_error(e.to_string()),
    }
    refresh_detail(client, app, selectors);
}

/// Fetch history for the open detail page, if any.
fn refresh_detail(client: &PromClient, app: &mut App, selectors: &[(String, String)]) {
    let Some(instance) = app.detail_instance().map(str::to_string) else {
        return;
    };
    match fetch_host_detail(client, JOB, selectors, &instance) {
        Ok(detail) => app.apply_detail(detail),
        Err(e) => {
            // Store an empty detail so a failing host isn't refetched every tick.
            app.detail = Some(model::HostDetail { instance, ..Default::default() });
            app.set_error(e.to_string());
        }
    }
}
