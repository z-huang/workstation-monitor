//! Terminal UI: hosts table + GPU stacked memory bars.

use std::collections::HashMap;

use chrono::{DateTime, Local};
use ratatui::layout::{Alignment, Constraint, Direction, Layout, Rect};
use ratatui::style::{Color, Modifier, Style};
use ratatui::text::{Line, Span};
use ratatui::symbols;
use ratatui::widgets::{
    Axis, Block, Borders, Chart, Dataset, GraphType, Paragraph,
};
use ratatui::Frame;

use crate::format;
use crate::model::{FleetSnapshot, GpuBar, Host, UserSeries};

const USER_PALETTE: [Color; 8] = [
    Color::Green,
    Color::Yellow,
    Color::Cyan,
    Color::LightMagenta,
    Color::Red,
    Color::Blue,
    Color::Magenta,
    Color::LightYellow,
];

const FREE_COLOR: Color = Color::DarkGray;
const BAR_FILL: char = '█';
const BAR_EMPTY: char = '░';
const PROGRESS_WIDTH: usize = 10;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Focus {
    Hosts,
    Gpu,
}

pub struct App {
    pub prometheus_url: String,
    pub job: String,
    pub refresh_secs: u64,
    pub snapshot: Option<FleetSnapshot>,
    pub last_refresh: Option<DateTime<Local>>,
    pub error: Option<String>,
    pub focus: Focus,
    pub hosts_scroll: usize,
    pub gpu_scroll: usize,
    pub user_colors: HashMap<String, Color>,
}

impl App {
    pub fn new(prometheus_url: String, job: String, refresh_secs: u64) -> Self {
        Self {
            prometheus_url,
            job,
            refresh_secs,
            snapshot: None,
            last_refresh: None,
            error: None,
            focus: Focus::Gpu,
            hosts_scroll: 0,
            gpu_scroll: 0,
            user_colors: HashMap::new(),
        }
    }

    pub fn apply_snapshot(&mut self, snap: FleetSnapshot) {
        for user in snap
            .users
            .iter()
            .chain(snap.charts.gpu_memory.iter().map(|s| &s.user))
            .chain(snap.charts.cpu.iter().map(|s| &s.user))
            .chain(snap.charts.memory.iter().map(|s| &s.user))
        {
            self.ensure_user_color(user);
        }
        self.snapshot = Some(snap);
        self.last_refresh = Some(Local::now());
        self.error = None;
        self.clamp_scroll();
    }

    fn ensure_user_color(&mut self, user: &str) {
        if self.user_colors.contains_key(user) {
            return;
        }
        let idx = self.user_colors.len() % USER_PALETTE.len();
        self.user_colors
            .insert(user.to_string(), USER_PALETTE[idx]);
    }

    pub fn set_error(&mut self, err: impl Into<String>) {
        self.error = Some(err.into());
    }

    pub fn toggle_focus(&mut self) {
        self.focus = match self.focus {
            Focus::Hosts => Focus::Gpu,
            Focus::Gpu => Focus::Hosts,
        };
    }

    pub fn scroll_up(&mut self, page: bool) {
        let step = if page { 10 } else { 1 };
        match self.focus {
            Focus::Hosts => {
                self.hosts_scroll = self.hosts_scroll.saturating_sub(step);
            }
            Focus::Gpu => {
                self.gpu_scroll = self.gpu_scroll.saturating_sub(step);
            }
        }
    }

    pub fn scroll_down(&mut self, page: bool, hosts_visible: usize, gpu_visible: usize) {
        let step = if page { 10 } else { 1 };
        match self.focus {
            Focus::Hosts => {
                let n = self.snapshot.as_ref().map(|s| s.hosts.len()).unwrap_or(0);
                let max = n.saturating_sub(hosts_visible);
                self.hosts_scroll = (self.hosts_scroll + step).min(max);
            }
            Focus::Gpu => {
                let n = self.snapshot.as_ref().map(|s| s.gpus.len()).unwrap_or(0);
                let max = n.saturating_sub(gpu_visible);
                self.gpu_scroll = (self.gpu_scroll + step).min(max);
            }
        }
    }

    fn clamp_scroll(&mut self) {
        if let Some(snap) = &self.snapshot {
            if self.hosts_scroll >= snap.hosts.len() && !snap.hosts.is_empty() {
                self.hosts_scroll = snap.hosts.len() - 1;
            }
            if self.gpu_scroll >= snap.gpus.len() && !snap.gpus.is_empty() {
                self.gpu_scroll = snap.gpus.len() - 1;
            }
        }
    }

    pub fn color_for_user(&self, user: &str) -> Color {
        self.user_colors
            .get(user)
            .copied()
            .unwrap_or(Color::White)
    }
}

pub struct VisibleRows {
    pub hosts: usize,
    pub gpus: usize,
}

pub fn draw(frame: &mut Frame, app: &App) -> VisibleRows {
    let area = frame.area();
    let chunks = Layout::default()
        .direction(Direction::Vertical)
        .constraints([
            Constraint::Length(1), // header
            Constraint::Min(6),    // body
            Constraint::Length(1), // status
        ])
        .split(area);

    draw_header(frame, chunks[0], app);

    let body = chunks[1];
    let cols = Layout::default()
        .direction(Direction::Horizontal)
        .constraints([Constraint::Percentage(50), Constraint::Percentage(50)])
        .split(body);

    let host_count = app.snapshot.as_ref().map(|s| s.hosts.len()).unwrap_or(0);
    let hosts_wanted = 3 + host_count;
    let hosts_h = hosts_wanted
        .min(cols[0].height.saturating_sub(8) as usize)
        .max(5)
        .min(cols[0].height as usize);

    let left = Layout::default()
        .direction(Direction::Vertical)
        .constraints([
            Constraint::Length(hosts_h as u16),
            Constraint::Min(3),
        ])
        .split(cols[0]);

    let hosts_visible = draw_hosts(frame, left[0], app);
    let gpus_visible = draw_gpu_section(frame, left[1], app);
    draw_user_charts(frame, cols[1], app);
    draw_status(frame, chunks[2], app);

    VisibleRows {
        hosts: hosts_visible,
        gpus: gpus_visible,
    }
}

fn draw_header(frame: &mut Frame, area: Rect, app: &App) {
    let refresh = match app.last_refresh {
        Some(t) => format!(
            "refreshed {} / {}s",
            t.format("%H:%M:%S"),
            app.refresh_secs
        ),
        None => "connecting…".to_string(),
    };
    let line = Line::from(vec![
        Span::styled(
            " fleet-tui ",
            Style::default()
                .fg(Color::Cyan)
                .add_modifier(Modifier::BOLD),
        ),
        Span::raw(" ".repeat(area.width.saturating_sub(12 + refresh.len() as u16) as usize)),
        Span::styled(refresh, Style::default().fg(Color::DarkGray)),
        Span::raw(" "),
    ]);
    frame.render_widget(Paragraph::new(line), area);
}

const HOST_NAME_W: usize = 12;
const HOST_LOAD_W: usize = 8;
const HOST_UPTIME_W: usize = 8;
/// Spaces before CPU / Mem / Load / Uptime columns.
const HOST_GAPS: usize = 4;
/// Minimum width for one progress column (bar + " 100%").
const HOST_BAR_COL_MIN: usize = 16;

fn host_col_widths(area_width: u16) -> (usize, usize) {
    let fixed = HOST_NAME_W + HOST_GAPS + HOST_LOAD_W + HOST_UPTIME_W;
    let avail = (area_width as usize).saturating_sub(fixed);
    let each = (avail / 2).max(HOST_BAR_COL_MIN);
    (each, each)
}

fn draw_hosts(frame: &mut Frame, area: Rect, app: &App) -> usize {
    let focused = app.focus == Focus::Hosts;
    let border = if focused {
        Style::default().fg(Color::Cyan)
    } else {
        Style::default().fg(Color::DarkGray)
    };
    let block = Block::default()
        .borders(Borders::ALL)
        .border_style(border)
        .title(" HOSTS ");
    let inner = block.inner(area);
    frame.render_widget(block, area);

    if inner.height == 0 {
        return 0;
    }

    let (cpu_w, mem_w) = host_col_widths(inner.width);

    let mut lines: Vec<Line> = Vec::new();
    lines.push(Line::from(vec![
        Span::styled(
            format!("{:<width$}", "Hostname", width = HOST_NAME_W),
            Style::default().add_modifier(Modifier::BOLD),
        ),
        Span::styled(
            format!(" {:<width$}", "CPU", width = cpu_w),
            Style::default().add_modifier(Modifier::BOLD),
        ),
        Span::styled(
            format!(" {:<width$}", "Mem", width = mem_w),
            Style::default().add_modifier(Modifier::BOLD),
        ),
        Span::styled(
            format!(" {:>width$}", "Load 1m", width = HOST_LOAD_W),
            Style::default().add_modifier(Modifier::BOLD),
        ),
        Span::styled(
            format!(" {:>width$}", "Uptime", width = HOST_UPTIME_W),
            Style::default().add_modifier(Modifier::BOLD),
        ),
    ]));

    let row_budget = inner.height.saturating_sub(1) as usize;
    let hosts = app
        .snapshot
        .as_ref()
        .map(|s| s.hosts.as_slice())
        .unwrap_or(&[]);

    if hosts.is_empty() {
        lines.push(Line::from(Span::styled(
            "  (no hosts)",
            Style::default().fg(Color::DarkGray),
        )));
    } else {
        let end = (app.hosts_scroll + row_budget).min(hosts.len());
        for host in &hosts[app.hosts_scroll..end] {
            lines.push(host_line(host, cpu_w, mem_w));
        }
    }

    frame.render_widget(Paragraph::new(lines), inner);
    row_budget
}

fn host_line(host: &Host, cpu_w: usize, mem_w: usize) -> Line<'static> {
    let name = if host.up {
        format!("{:<width$}", truncate(&host.hostname, HOST_NAME_W), width = HOST_NAME_W)
    } else {
        format!(
            "{:<width$}↓",
            truncate(&host.hostname, HOST_NAME_W.saturating_sub(1)),
            width = HOST_NAME_W.saturating_sub(1)
        )
    };
    let name_style = if host.up {
        Style::default()
    } else {
        Style::default().fg(Color::Red).add_modifier(Modifier::DIM)
    };

    let (cpu_bar, cpu_style) =
        progress_bar(host.up.then_some(host.cpu_percent).flatten(), cpu_w);
    let (mem_bar, mem_style) =
        progress_bar(host.up.then_some(host.mem_percent).flatten(), mem_w);

    let load = if host.up {
        host.load_1
            .map(format::load)
            .unwrap_or_else(|| "-".into())
    } else {
        "-".into()
    };
    let uptime = if host.up {
        host.uptime_seconds
            .map(format::uptime)
            .unwrap_or_else(|| "-".into())
    } else {
        "-".into()
    };

    Line::from(vec![
        Span::styled(name, name_style),
        Span::styled(format!(" {cpu_bar:<cpu_w$}"), cpu_style),
        Span::styled(format!(" {mem_bar:<mem_w$}"), mem_style),
        Span::raw(format!(" {load:>width$}", width = HOST_LOAD_W)),
        Span::raw(format!(" {uptime:>width$}", width = HOST_UPTIME_W)),
    ])
}

fn progress_bar(value: Option<f64>, col_width: usize) -> (String, Style) {
    // Reserve room for " 100%" (or " -"); bar fills the rest.
    let pct_w = 5usize; // leading space + up to 4 chars ("100%")
    let bar_w = col_width.saturating_sub(pct_w).max(PROGRESS_WIDTH.min(col_width));

    let Some(v) = value else {
        let empty: String = std::iter::repeat(BAR_EMPTY)
            .take(bar_w)
            .chain(" -".chars())
            .collect();
        return (empty, Style::default().fg(Color::DarkGray));
    };
    let v = v.clamp(0.0, 100.0);
    let filled = ((v / 100.0) * bar_w as f64).round() as usize;
    let filled = filled.min(bar_w);
    let mut bar = String::new();
    for i in 0..bar_w {
        if i < filled {
            bar.push(BAR_FILL);
        } else {
            bar.push(BAR_EMPTY);
        }
    }
    bar.push(' ');
    bar.push_str(&format::percent_int(v));
    let color = if v >= 90.0 {
        Color::Red
    } else if v >= 70.0 {
        Color::Yellow
    } else {
        Color::Green
    };
    (bar, Style::default().fg(color))
}

fn draw_gpu_section(frame: &mut Frame, area: Rect, app: &App) -> usize {
    let focused = app.focus == Focus::Gpu;
    let border = if focused {
        Style::default().fg(Color::Cyan)
    } else {
        Style::default().fg(Color::DarkGray)
    };
    let block = Block::default()
        .borders(Borders::ALL)
        .border_style(border)
        .title(" GPU ");
    let inner = block.inner(area);
    frame.render_widget(block, area);

    if inner.height < 2 {
        return 0;
    }

    let legend_h = legend_height(app, inner.width);
    let axis_h = 1u16;
    let chart_h = inner
        .height
        .saturating_sub(axis_h + legend_h)
        .max(1);

    let parts = Layout::default()
        .direction(Direction::Vertical)
        .constraints([
            Constraint::Length(chart_h),
            Constraint::Length(axis_h),
            Constraint::Length(legend_h),
        ])
        .split(inner);

    let gpus_visible = draw_gpu_chart(frame, parts[0], app);
    draw_x_axis(frame, parts[1], app, parts[0]);
    draw_legend(frame, parts[2], app);
    gpus_visible
}

fn draw_gpu_chart(frame: &mut Frame, area: Rect, app: &App) -> usize {
    let gpus = app
        .snapshot
        .as_ref()
        .map(|s| s.gpus.as_slice())
        .unwrap_or(&[]);
    let max_total = app
        .snapshot
        .as_ref()
        .map(|s| s.max_gpu_total)
        .unwrap_or(0.0)
        .max(1.0);
    let axis_max = format::nice_bytes_ceil(max_total).max(1.0);

    if gpus.is_empty() {
        frame.render_widget(
            Paragraph::new(Span::styled(
                "  (no GPUs)",
                Style::default().fg(Color::DarkGray),
            )),
            area,
        );
        return 0;
    }

    let label_w = gpu_label_width(gpus);
    let free_w = 12usize;
    let gap = 1usize;
    let bar_w = (area.width as usize)
        .saturating_sub(label_w + free_w + gap * 2)
        .max(4);

    let row_budget = area.height as usize;
    let end = (app.gpu_scroll + row_budget).min(gpus.len());
    let mut lines = Vec::new();

    for gpu in &gpus[app.gpu_scroll..end] {
        lines.push(gpu_line(gpu, app, label_w, bar_w, free_w, axis_max));
    }

    frame.render_widget(Paragraph::new(lines), area);
    row_budget
}

fn gpu_label_width(gpus: &[GpuBar]) -> usize {
    gpus.iter()
        .map(|g| g.label().len())
        .max()
        .unwrap_or(8)
        .clamp(8, 20)
}

fn gpu_line(
    gpu: &GpuBar,
    app: &App,
    label_w: usize,
    bar_w: usize,
    free_w: usize,
    max_total: f64,
) -> Line<'static> {
    let label = format!("{:>width$}", gpu.label(), width = label_w);
    let bar_cols = ((gpu.total_bytes / max_total) * bar_w as f64).round() as usize;
    let bar_cols = bar_cols.clamp(1, bar_w);

    let mut spans = vec![Span::raw(label), Span::raw(" ")];
    let mut remaining = bar_cols;

    for seg in &gpu.segments {
        if remaining == 0 {
            break;
        }
        let w = ((seg.bytes / gpu.total_bytes) * bar_cols as f64).round() as usize;
        let w = w.min(remaining);
        if w == 0 {
            continue;
        }
        let color = app.color_for_user(&seg.user);
        spans.push(Span::styled(
            BAR_FILL.to_string().repeat(w),
            Style::default().fg(color),
        ));
        remaining = remaining.saturating_sub(w);
    }

    if remaining > 0 {
        spans.push(Span::styled(
            BAR_EMPTY.to_string().repeat(remaining),
            Style::default().fg(FREE_COLOR),
        ));
    }

    let pad = bar_w.saturating_sub(bar_cols);
    if pad > 0 {
        spans.push(Span::raw(" ".repeat(pad)));
    }

    spans.push(Span::raw(" "));
    spans.push(Span::styled(
        format!("{:>width$}", format::bytes(gpu.free_bytes), width = free_w),
        Style::default().fg(Color::Gray),
    ));

    Line::from(spans)
}

fn draw_x_axis(frame: &mut Frame, area: Rect, app: &App, chart_area: Rect) {
    let max_total = app
        .snapshot
        .as_ref()
        .map(|s| s.max_gpu_total)
        .unwrap_or(0.0);
    if max_total <= 0.0 {
        frame.render_widget(Paragraph::new(""), area);
        return;
    }
    let axis_max = format::nice_bytes_ceil(max_total).max(1.0);

    let gpus = app.snapshot.as_ref().map(|s| s.gpus.as_slice()).unwrap_or(&[]);
    let label_w = gpu_label_width(gpus);
    let free_w = 12usize;
    let bar_w = (chart_area.width as usize)
        .saturating_sub(label_w + free_w + 2)
        .max(4);

    let ticks = 5usize;
    let mut axis = " ".repeat(label_w + 1);
    let mut positions: Vec<(usize, String)> = Vec::new();
    for i in 0..ticks {
        let frac = i as f64 / (ticks - 1) as f64;
        let bytes = axis_max * frac;
        let label = format::bytes_axis(bytes);
        let col = ((frac * (bar_w.saturating_sub(1)) as f64).round() as usize).min(bar_w);
        positions.push((col, label));
    }

    let mut buf = vec![' '; bar_w];
    for (col, label) in &positions {
        let chars: Vec<char> = label.chars().collect();
        let start = (*col).min(bar_w.saturating_sub(chars.len()));
        for (i, ch) in chars.into_iter().enumerate() {
            if start + i < bar_w {
                buf[start + i] = ch;
            }
        }
    }
    axis.push_str(&buf.into_iter().collect::<String>());
    frame.render_widget(
        Paragraph::new(Span::styled(axis, Style::default().fg(Color::DarkGray))),
        area,
    );
}

fn legend_height(app: &App, width: u16) -> u16 {
    let items = legend_items(app);
    if items.is_empty() {
        return 1;
    }
    // Rough wrap estimate.
    let mut rows = 1u16;
    let mut used = 0usize;
    for (name, _) in &items {
        let need = name.len() + 4; // " ■ name"
        if used + need > width as usize && used > 0 {
            rows += 1;
            used = 0;
        }
        used += need;
    }
    rows.max(1)
}

fn legend_items(app: &App) -> Vec<(String, Color)> {
    let mut items = Vec::new();
    if let Some(snap) = &app.snapshot {
        for user in &snap.users {
            items.push((user.clone(), app.color_for_user(user)));
        }
    }
    items.push(("Free".into(), FREE_COLOR));
    items
}

fn draw_legend(frame: &mut Frame, area: Rect, app: &App) {
    let items = legend_items(app);
    let mut spans: Vec<Span> = Vec::new();
    for (i, (name, color)) in items.iter().enumerate() {
        if i > 0 {
            spans.push(Span::raw("  "));
        }
        spans.push(Span::styled("■ ", Style::default().fg(*color)));
        spans.push(Span::raw(name.clone()));
    }
    frame.render_widget(Paragraph::new(Line::from(spans)), area);
}

fn draw_status(frame: &mut Frame, area: Rect, app: &App) {
    let line = if let Some(err) = &app.error {
        Line::from(Span::styled(
            format!(" error: {err}   r retry  q quit "),
            Style::default().fg(Color::Red),
        ))
    } else {
        Line::from(vec![
            Span::styled(
                format!(" {} ", app.prometheus_url),
                Style::default().fg(Color::DarkGray),
            ),
            Span::styled(
                format!("job={} ", app.job),
                Style::default().fg(Color::DarkGray),
            ),
            Span::raw("  Tab focus  ↑↓ scroll  r refresh  q quit "),
        ])
    };
    frame.render_widget(Paragraph::new(line), area);
}

#[derive(Clone, Copy)]
enum SeriesFmt {
    Bytes,
    CpuPercent,
}

fn draw_user_charts(frame: &mut Frame, area: Rect, app: &App) {
    let panels = Layout::default()
        .direction(Direction::Vertical)
        .constraints([
            Constraint::Ratio(1, 3),
            Constraint::Ratio(1, 3),
            Constraint::Ratio(1, 3),
        ])
        .split(area);

    let (gpu, cpu, mem, range) = match &app.snapshot {
        Some(s) => (
            s.charts.gpu_memory.as_slice(),
            s.charts.cpu.as_slice(),
            s.charts.memory.as_slice(),
            s.charts.range_secs,
        ),
        None => (&[][..], &[][..], &[][..], 3600.0),
    };

    draw_series_panel(
        frame,
        panels[0],
        " GPU memory used ",
        gpu,
        range,
        app,
        SeriesFmt::Bytes,
    );
    draw_series_panel(
        frame,
        panels[1],
        " CPU ",
        cpu,
        range,
        app,
        SeriesFmt::CpuPercent,
    );
    draw_series_panel(
        frame,
        panels[2],
        " Memory ",
        mem,
        range,
        app,
        SeriesFmt::Bytes,
    );
}

fn draw_series_panel(
    frame: &mut Frame,
    area: Rect,
    title: &str,
    series: &[UserSeries],
    range_secs: f64,
    app: &App,
    fmt: SeriesFmt,
) {
    let block = Block::default()
        .borders(Borders::ALL)
        .border_style(Style::default().fg(Color::DarkGray))
        .title(title);
    let inner = block.inner(area);
    frame.render_widget(block, area);

    if inner.width < 10 || inner.height < 3 {
        return;
    }

    let parts = Layout::default()
        .direction(Direction::Horizontal)
        .constraints([
            Constraint::Min(20),
            Constraint::Length(1), // padding between chart and legend
            Constraint::Length(22),
        ])
        .split(inner);

    draw_series_chart(frame, parts[0], series, range_secs, app, fmt);
    draw_series_legend(frame, parts[2], series, app, fmt);
}

fn draw_series_chart(
    frame: &mut Frame,
    area: Rect,
    series: &[UserSeries],
    range_secs: f64,
    app: &App,
    fmt: SeriesFmt,
) {
    if series.is_empty() {
        frame.render_widget(
            Paragraph::new(Span::styled(
                "no data",
                Style::default().fg(Color::DarkGray),
            )),
            area,
        );
        return;
    }

    let mut y_max = series
        .iter()
        .flat_map(|s| s.points.iter().map(|(_, y)| *y))
        .fold(0.0_f64, f64::max);
    if y_max <= 0.0 {
        y_max = 1.0;
    }
    // Nice integer-friendly upper bound, with light headroom.
    y_max = match fmt {
        SeriesFmt::Bytes => format::nice_bytes_ceil(y_max * 1.05),
        SeriesFmt::CpuPercent => format::nice_ceil(y_max * 1.05),
    };

    let datasets: Vec<Dataset> = series
        .iter()
        .map(|s| {
            Dataset::default()
                .name(s.user.as_str())
                .marker(symbols::Marker::Braille)
                .graph_type(GraphType::Line)
                .style(Style::default().fg(app.color_for_user(&s.user)))
                .data(&s.points)
        })
        .collect();

    let x_labels = vec![
        Span::styled("60", Style::default().fg(Color::DarkGray)),
        Span::styled("30", Style::default().fg(Color::DarkGray)),
        Span::styled("0", Style::default().fg(Color::DarkGray)),
    ];
    let y_labels = match fmt {
        SeriesFmt::Bytes => vec![
            Span::raw(format::bytes_axis(0.0)),
            Span::raw(format::bytes_axis(y_max / 2.0)),
            Span::raw(format::bytes_axis(y_max)),
        ],
        SeriesFmt::CpuPercent => vec![
            Span::raw("0%"),
            Span::raw(format!("{:.0}%", (y_max / 2.0).round())),
            Span::raw(format!("{:.0}%", y_max.round())),
        ],
    };

    let chart = Chart::new(datasets)
        .x_axis(
            Axis::default()
                .title("min")
                .bounds([0.0, range_secs.max(1.0)])
                .labels(x_labels)
                .style(Style::default().fg(Color::DarkGray)),
        )
        .y_axis(
            Axis::default()
                .bounds([0.0, y_max])
                .labels(y_labels)
                .labels_alignment(Alignment::Right)
                .style(Style::default().fg(Color::DarkGray)),
        );
    frame.render_widget(chart, area);
}

fn draw_series_legend(
    frame: &mut Frame,
    area: Rect,
    series: &[UserSeries],
    app: &App,
    fmt: SeriesFmt,
) {
    let mut lines = vec![Line::from(vec![
        Span::styled(
            format!("{:<12}", "Name"),
            Style::default()
                .fg(Color::DarkGray)
                .add_modifier(Modifier::BOLD),
        ),
        Span::styled(
            format!("{:>8}", "Last"),
            Style::default()
                .fg(Color::DarkGray)
                .add_modifier(Modifier::BOLD),
        ),
    ])];

    for s in series {
        let last = match fmt {
            SeriesFmt::Bytes => format::bytes(s.last),
            SeriesFmt::CpuPercent => format::cpu_percent(s.last),
        };
        let color = app.color_for_user(&s.user);
        lines.push(Line::from(vec![
            Span::styled("■ ", Style::default().fg(color)),
            Span::styled(
                format!("{:<10}", truncate(&s.user, 10)),
                Style::default().fg(color),
            ),
            Span::raw(format!("{last:>8}")),
        ]));
    }

    frame.render_widget(Paragraph::new(lines), area);
}

fn truncate(s: &str, max: usize) -> String {
    if s.chars().count() <= max {
        s.to_string()
    } else {
        let mut out: String = s.chars().take(max.saturating_sub(1)).collect();
        out.push('…');
        out
    }
}
