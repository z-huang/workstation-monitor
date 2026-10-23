//! fleet-tui: Hosts overview + GPU memory stacked bars via Prometheus.

mod format;
mod model;
mod prom;
mod ui;

use std::time::{Duration, Instant};

use anyhow::Result;
use clap::Parser;
use crossterm::event::{
    self, DisableMouseCapture, EnableMouseCapture, Event, KeyCode, KeyEventKind, KeyModifiers,
    MouseEventKind,
};
use crossterm::execute;
use crossterm::terminal::{
    disable_raw_mode, enable_raw_mode, EnterAlternateScreen, LeaveAlternateScreen,
};
use ratatui::backend::CrosstermBackend;
use ratatui::Terminal;

use model::{fetch_fleet, parse_selectors};
use prom::PromClient;
use ui::{draw, App, Focus, VisibleRows};

/// Compile-time default selectors (`KEY=VALUE,...`), set via:
/// `FLEET_DEFAULT_SELECTORS=machine_type=workstation cargo build --release`
const COMPILE_DEFAULT_SELECTORS: Option<&str> = option_env!("FLEET_DEFAULT_SELECTORS");

#[derive(Debug, Parser)]
#[command(name = "fleet-tui", about = "Fleet hosts + GPU memory TUI via Prometheus")]
struct Args {
    /// Prometheus base URL
    #[arg(
        long = "prometheus-url",
        env = "PROMETHEUS_URL",
        default_value = "http://localhost:9090"
    )]
    prometheus_url: String,

    /// Prometheus scrape job name
    #[arg(long, default_value = "workstation")]
    job: String,

    /// Extra PromQL label matcher (repeatable or comma-separated).
    /// Example: `--selector machine_type=workstation`
    /// Runtime values override compile-time `FLEET_DEFAULT_SELECTORS`.
    #[arg(
        long = "selector",
        value_name = "KEY=VALUE",
        action = clap::ArgAction::Append,
        env = "FLEET_SELECTORS",
        value_delimiter = ','
    )]
    selectors: Vec<String>,

    /// Only show users with uid >= this value (hides system accounts)
    #[arg(long = "min-uid", env = "FLEET_MIN_UID", default_value_t = 10000)]
    min_uid: u32,

    /// Refresh interval in seconds
    #[arg(long, default_value_t = 5)]
    refresh: u64,
}

fn main() -> Result<()> {
    let args = Args::parse();
    let selectors = resolve_selectors(&args.selectors)?;
    let client = PromClient::new(&args.prometheus_url)?;
    let mut app = App::new(args.refresh);

    enable_raw_mode()?;
    let mut out = std::io::stdout();
    execute!(out, EnterAlternateScreen, EnableMouseCapture)?;
    let backend = CrosstermBackend::new(out);
    let mut terminal = Terminal::new(backend)?;

    let run_result = run_loop(&mut terminal, &client, &mut app, &args, &selectors);

    disable_raw_mode()?;
    execute!(terminal.backend_mut(), DisableMouseCapture, LeaveAlternateScreen)?;
    run_result
}

/// Prefer runtime `--selector` / `FLEET_SELECTORS`; else compile-time defaults.
fn resolve_selectors(cli: &[String]) -> Result<Vec<(String, String)>> {
    if !cli.is_empty() {
        return parse_selectors(cli);
    }
    let Some(defaults) = COMPILE_DEFAULT_SELECTORS else {
        return Ok(Vec::new());
    };
    let raw: Vec<String> = defaults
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
    args: &Args,
    selectors: &[(String, String)],
) -> Result<()> {
    let refresh = Duration::from_secs(args.refresh.max(1));
    let mut last_fetch = Instant::now()
        .checked_sub(refresh)
        .unwrap_or_else(Instant::now);
    let mut visible = VisibleRows::default();

    loop {
        if last_fetch.elapsed() >= refresh {
            match fetch_fleet(client, &args.job, selectors, args.min_uid) {
                Ok(snap) => app.apply_snapshot(snap),
                Err(e) => app.set_error(e.to_string()),
            }
            last_fetch = Instant::now();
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
            KeyCode::Char('r') => {
                match fetch_fleet(client, &args.job, selectors, args.min_uid) {
                    Ok(snap) => app.apply_snapshot(snap),
                    Err(e) => app.set_error(e.to_string()),
                }
                last_fetch = Instant::now();
            }
            KeyCode::Tab => app.toggle_focus(),
            KeyCode::Char(' ') | KeyCode::Enter => {
                if app.focus == Focus::Hosts {
                    app.toggle_host_selection();
                }
            }
            KeyCode::Char('a') => {
                if app.focus == Focus::Hosts {
                    app.select_all_hosts();
                }
            }
            KeyCode::Up | KeyCode::Char('k') => app.scroll_up(false, visible.hosts),
            KeyCode::Down | KeyCode::Char('j') => {
                app.scroll_down(false, visible.hosts, visible.gpus);
            }
            KeyCode::PageUp => app.scroll_up(true, visible.hosts),
            KeyCode::PageDown => {
                app.scroll_down(true, visible.hosts, visible.gpus);
            }
            _ => {}
        }
    }
    Ok(())
}
