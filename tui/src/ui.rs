//! Terminal UI: hosts table + GPU stacked memory bars.

use std::cmp::Ordering;
use std::collections::HashSet;
use std::collections::HashMap;

use chrono::{DateTime, Local};
use ratatui::layout::{Alignment, Constraint, Direction, Layout, Position, Rect};
use ratatui::style::{Color, Modifier, Style};
use ratatui::text::{Line, Span};
use ratatui::symbols;
use ratatui::widgets::{
    Axis, Block, BorderType, Borders, Chart, Clear, Dataset, GraphType, Paragraph, Scrollbar,
    ScrollbarOrientation, ScrollbarState,
};
use ratatui::Frame;

use crate::format;
use crate::model::{
    aggregate_user_series, FleetSnapshot, GpuBar, Host, HostDetail, Segment, UserSeries,
    OTHER_USER,
};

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
const OTHER_COLOR: Color = Color::Gray;
/// CPU chart hides users whose latest usage is below this percentage.
const CPU_MIN_PERCENT: f64 = 1.0;
const BAR_FILL: char = '█';
/// Left-aligned partial blocks indexed by eighths filled (0 unused).
const BAR_EIGHTHS: [char; 8] = [' ', '▏', '▎', '▍', '▌', '▋', '▊', '▉'];
const PROGRESS_WIDTH: usize = 10;
const PANEL_BORDER_COLOR: Color = Color::Gray;
const FOCUS_COLOR: Color = Color::Cyan;
const TITLE_NAME_STYLE: Style = Style::new().fg(FOCUS_COLOR).add_modifier(Modifier::BOLD);

/// Bordered panel. The focused one gets a thick cyan border so it stands
/// out from the rest.
fn panel(title: Line<'static>, focused: bool) -> Block<'static> {
    let block = Block::default()
        .borders(Borders::ALL)
        .title(title);
    if focused {
        block
            .border_type(BorderType::Thick)
            .border_style(Style::new().fg(FOCUS_COLOR))
    } else {
        block.border_style(Style::new().fg(PANEL_BORDER_COLOR))
    }
}

/// Panel title text in the standard style.
fn panel_title(text: String) -> Line<'static> {
    Line::from(Span::styled(text, TITLE_NAME_STYLE))
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Focus {
    Hosts,
    Gpu,
    /// One of the right-hand user charts; arrow keys scroll its legend.
    Chart(ChartKind),
}

/// Hosts table column the rows are sorted by.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum HostSort {
    Hostname,
    Cpu,
    Mem,
    Load,
    Uptime,
}

impl HostSort {
    /// Value compared for metric columns; down hosts have none.
    fn metric(self, host: &Host) -> Option<f64> {
        if !host.up {
            return None;
        }
        match self {
            HostSort::Hostname => None,
            HostSort::Cpu => host.cpu_percent,
            HostSort::Mem => host.mem_percent,
            HostSort::Load => host.load_1,
            HostSort::Uptime => host.uptime_seconds,
        }
    }

    /// Orders `a` before `b`. Hosts without a value sort last either way;
    /// ties fall back to hostname.
    fn compare(self, a: &Host, b: &Host, desc: bool) -> Ordering {
        let dir = |o: Ordering| if desc { o.reverse() } else { o };
        let by_name = a.hostname.cmp(&b.hostname);
        if self == HostSort::Hostname {
            return dir(by_name);
        }
        match (self.metric(a), self.metric(b)) {
            (Some(x), Some(y)) => dir(x.partial_cmp(&y).unwrap_or(Ordering::Equal)),
            (Some(_), None) => Ordering::Less,
            (None, Some(_)) => Ordering::Greater,
            (None, None) => Ordering::Equal,
        }
        .then(by_name)
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum View {
    Fleet,
    /// Detail page for the host with this `instance` label.
    Host(String),
}

pub struct App {
    pub refresh_secs: u64,
    pub snapshot: Option<FleetSnapshot>,
    pub last_refresh: Option<DateTime<Local>>,
    pub error: Option<String>,
    pub focus: Focus,
    pub hosts_scroll: usize,
    pub hosts_cursor: usize,
    pub host_sort: HostSort,
    pub host_sort_desc: bool,
    /// Selected host `instance` labels. Empty means show all hosts.
    pub selected_hosts: HashSet<String>,
    pub gpu_scroll: usize,
    /// Scroll offset of each user-chart legend, indexed by [`ChartKind::index`].
    pub legend_scroll: [usize; 3],
    pub user_colors: HashMap<String, Color>,
    /// Last mouse position, for hover effects on the GPU bars.
    pub mouse: Option<(u16, u16)>,
    pub view: View,
    /// History for the detail page; may lag `view` until the next fetch.
    pub detail: Option<HostDetail>,
}

impl App {
    pub fn new(refresh_secs: u64) -> Self {
        Self {
            refresh_secs,
            snapshot: None,
            last_refresh: None,
            error: None,
            focus: Focus::Hosts,
            hosts_scroll: 0,
            hosts_cursor: 0,
            host_sort: HostSort::Hostname,
            host_sort_desc: false,
            selected_hosts: HashSet::new(),
            gpu_scroll: 0,
            legend_scroll: [0; 3],
            user_colors: HashMap::new(),
            mouse: None,
            view: View::Fleet,
            detail: None,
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
        let known: HashSet<&str> = snap.hosts.iter().map(|h| h.instance.as_str()).collect();
        self.selected_hosts
            .retain(|inst| known.contains(inst.as_str()));
        let cursor_host = self.cursor_instance();
        self.snapshot = Some(snap);
        self.sort_hosts(cursor_host);
        self.last_refresh = Some(Local::now());
        self.error = None;
        self.clamp_scroll();
    }

    fn cursor_instance(&self) -> Option<String> {
        let snap = self.snapshot.as_ref()?;
        snap.hosts.get(self.hosts_cursor).map(|h| h.instance.clone())
    }

    /// Re-sorts the hosts table, keeping the cursor on `cursor_host`.
    fn sort_hosts(&mut self, cursor_host: Option<String>) {
        let Some(snap) = self.snapshot.as_mut() else {
            return;
        };
        let (key, desc) = (self.host_sort, self.host_sort_desc);
        snap.hosts.sort_by(|a, b| key.compare(a, b, desc));
        if let Some(idx) = cursor_host
            .and_then(|inst| snap.hosts.iter().position(|h| h.instance == inst))
        {
            self.hosts_cursor = idx;
        }
    }

    /// Header click: sort by `key`, or reverse if already sorted by it.
    /// Metric columns start descending, hostname ascending.
    fn set_host_sort(&mut self, key: HostSort, hosts_visible: usize) {
        if self.host_sort == key {
            self.host_sort_desc = !self.host_sort_desc;
        } else {
            self.host_sort = key;
            self.host_sort_desc = key != HostSort::Hostname;
        }
        let cursor_host = self.cursor_instance();
        self.sort_hosts(cursor_host);
        self.reveal_hosts_cursor(hosts_visible);
    }

    /// Scrolls the hosts table so the cursor row is visible. A zero count
    /// means the table wasn't drawn (detail page), so leave the scroll alone.
    pub fn reveal_hosts_cursor(&mut self, hosts_visible: usize) {
        if hosts_visible > 0 {
            self.move_hosts_cursor(0, hosts_visible);
        }
    }

    fn ensure_user_color(&mut self, user: &str) {
        if user == OTHER_USER || self.user_colors.contains_key(user) {
            return;
        }
        let idx = self.user_colors.len() % USER_PALETTE.len();
        self.user_colors
            .insert(user.to_string(), USER_PALETTE[idx]);
    }

    pub fn apply_detail(&mut self, detail: HostDetail) {
        self.detail = Some(detail);
        self.error = None;
    }

    /// Instance shown on the detail page, if it is open.
    pub fn detail_instance(&self) -> Option<&str> {
        match &self.view {
            View::Host(inst) => Some(inst),
            View::Fleet => None,
        }
    }

    /// Detail page is open but its data belongs to another host (or none yet).
    pub fn detail_stale(&self) -> bool {
        self.detail_instance()
            .is_some_and(|inst| self.detail.as_ref().is_none_or(|d| d.instance != inst))
    }

    /// Open the detail page for the host under the cursor.
    pub fn open_host_detail(&mut self) {
        let Some(host) = self.snapshot.as_ref().and_then(|s| s.hosts.get(self.hosts_cursor)) else {
            return;
        };
        self.view = View::Host(host.instance.clone());
    }

    pub fn close_host_detail(&mut self) {
        self.view = View::Fleet;
    }

    /// Move the detail page to the previous / next host in the hosts table.
    pub fn step_host_detail(&mut self, delta: isize, hosts_visible: usize) {
        self.move_hosts_cursor(delta, hosts_visible);
        self.open_host_detail();
    }

    pub fn set_error(&mut self, err: impl Into<String>) {
        self.error = Some(err.into());
    }

    /// Tab / Shift+Tab: cycle Hosts → GPU → the three charts.
    pub fn cycle_focus(&mut self, forward: bool) {
        const ORDER: [Focus; 5] = [
            Focus::Hosts,
            Focus::Gpu,
            Focus::Chart(ChartKind::GpuMemory),
            Focus::Chart(ChartKind::Cpu),
            Focus::Chart(ChartKind::Memory),
        ];
        let i = ORDER.iter().position(|&f| f == self.focus).unwrap_or(0);
        let step = if forward { 1 } else { ORDER.len() - 1 };
        self.focus = ORDER[(i + step) % ORDER.len()];
    }

    pub fn toggle_host_selection(&mut self) {
        let Some(snap) = &self.snapshot else {
            return;
        };
        let Some(host) = snap.hosts.get(self.hosts_cursor) else {
            return;
        };
        let key = host.instance.clone();
        if !self.selected_hosts.remove(&key) {
            self.selected_hosts.insert(key);
        }
        self.gpu_scroll = 0;
    }

    /// Select every host, or clear the selection if all are already selected.
    pub fn select_all_hosts(&mut self) {
        let Some(snap) = &self.snapshot else {
            return;
        };
        let all: HashSet<String> = snap.hosts.iter().map(|h| h.instance.clone()).collect();
        if all.is_empty() {
            return;
        }
        if self.selected_hosts == all {
            self.selected_hosts.clear();
        } else {
            self.selected_hosts = all;
        }
        self.gpu_scroll = 0;
    }

    /// None = no filter (show all). Some = only these instances.
    pub fn selected_instances(&self) -> Option<&HashSet<String>> {
        if self.selected_hosts.is_empty() {
            None
        } else {
            Some(&self.selected_hosts)
        }
    }

    fn selected_hostnames(&self) -> Option<HashSet<String>> {
        let allow = self.selected_instances()?;
        let snap = self.snapshot.as_ref()?;
        Some(
            snap.hosts
                .iter()
                .filter(|h| allow.contains(&h.instance))
                .map(|h| h.hostname.clone())
                .collect(),
        )
    }

    pub fn filtered_gpus(&self) -> Vec<&GpuBar> {
        let Some(snap) = &self.snapshot else {
            return Vec::new();
        };
        match self.selected_hostnames() {
            None => snap.gpus.iter().collect(),
            Some(names) => snap
                .gpus
                .iter()
                .filter(|g| names.contains(&g.hostname))
                .collect(),
        }
    }

    pub fn filtered_max_gpu_total(&self) -> f64 {
        if self.selected_instances().is_none() {
            return self
                .snapshot
                .as_ref()
                .map(|s| s.max_gpu_total)
                .unwrap_or(0.0);
        }
        self.filtered_gpus()
            .iter()
            .map(|g| g.total_bytes)
            .fold(0.0_f64, f64::max)
    }

    pub fn filtered_gpu_users(&self) -> Vec<String> {
        let mut users: Vec<String> = self
            .filtered_gpus()
            .iter()
            .flat_map(|g| g.segments.iter().map(|s| s.user.clone()))
            .collect();
        users.sort();
        users.dedup();
        users
    }

    pub fn filtered_chart_series(&self, which: ChartKind) -> Vec<UserSeries> {
        let Some(snap) = &self.snapshot else {
            return Vec::new();
        };
        let raw = match which {
            ChartKind::GpuMemory => snap.charts.gpu_memory.as_slice(),
            ChartKind::Cpu => snap.charts.cpu.as_slice(),
            ChartKind::Memory => snap.charts.memory.as_slice(),
        };
        let mut series = aggregate_user_series(raw, self.selected_instances());
        if matches!(which, ChartKind::Cpu) {
            series.retain(|s| s.last >= CPU_MIN_PERCENT);
        }
        series
    }

    /// Arrow / page keys: move the hosts cursor, or scroll the focused pane.
    pub fn scroll(&mut self, delta: isize, visible: &VisibleRows) {
        match self.focus {
            Focus::Hosts => self.move_hosts_cursor(delta, visible.hosts),
            Focus::Gpu => self.scroll_pane(Pane::Gpu, delta, visible),
            Focus::Chart(kind) => self.scroll_pane(Pane::Legend(kind), delta, visible),
        }
    }

    /// Mouse wheel over `pane`: scroll its viewport by `delta` rows without
    /// changing focus. The hosts cursor is pulled along to stay in view.
    pub fn scroll_pane(&mut self, pane: Pane, delta: isize, visible: &VisibleRows) {
        match pane {
            Pane::Hosts => {
                let n = self.snapshot.as_ref().map(|s| s.hosts.len()).unwrap_or(0);
                let max = n.saturating_sub(visible.hosts);
                self.hosts_scroll = offset_by(self.hosts_scroll, delta, max);
                let last = (self.hosts_scroll + visible.hosts.max(1) - 1).min(n.saturating_sub(1));
                self.hosts_cursor = self.hosts_cursor.clamp(self.hosts_scroll, last);
            }
            Pane::Gpu => {
                let max = self.filtered_gpus().len().saturating_sub(visible.gpus);
                self.gpu_scroll = offset_by(self.gpu_scroll, delta, max);
            }
            Pane::Legend(kind) => {
                let i = kind.index();
                let n = self.filtered_chart_series(kind).len();
                let max = n.saturating_sub(visible.legends[i].1);
                self.legend_scroll[i] = offset_by(self.legend_scroll[i], delta, max);
            }
        }
    }

    /// Left click: focus the pane under the cursor; on a host row, also move
    /// the hosts cursor there.
    pub fn click(&mut self, col: u16, row: u16, visible: &VisibleRows) {
        match visible.pane_at(col, row) {
            Some(Pane::Hosts) => {
                self.focus = Focus::Hosts;
                let pos = Position::new(col, row);
                if let Some(&(_, key)) = visible.host_header.iter().find(|(r, _)| r.contains(pos)) {
                    self.set_host_sort(key, visible.hosts);
                    return;
                }
                // Rows below the top border and the column header.
                let first = visible.hosts_area.y + 2;
                let n = self.snapshot.as_ref().map(|s| s.hosts.len()).unwrap_or(0);
                if row >= first && ((row - first) as usize) < visible.hosts {
                    let idx = self.hosts_scroll + (row - first) as usize;
                    if idx < n {
                        self.hosts_cursor = idx;
                    }
                }
            }
            Some(Pane::Gpu) => self.focus = Focus::Gpu,
            _ => {
                let pos = Position::new(col, row);
                if let Some(kind) = ChartKind::ALL
                    .into_iter()
                    .find(|k| visible.charts[k.index()].contains(pos))
                {
                    self.focus = Focus::Chart(kind);
                }
            }
        }
    }

    fn move_hosts_cursor(&mut self, delta: isize, visible: usize) {
        let n = self.snapshot.as_ref().map(|s| s.hosts.len()).unwrap_or(0);
        if n == 0 {
            self.hosts_cursor = 0;
            self.hosts_scroll = 0;
            return;
        }
        let next = (self.hosts_cursor as isize + delta).clamp(0, n as isize - 1) as usize;
        self.hosts_cursor = next;
        let vis = visible.max(1);
        if self.hosts_cursor < self.hosts_scroll {
            self.hosts_scroll = self.hosts_cursor;
        } else if self.hosts_cursor >= self.hosts_scroll + vis {
            self.hosts_scroll = self.hosts_cursor + 1 - vis;
        }
    }

    fn clamp_scroll(&mut self) {
        let host_n = self.snapshot.as_ref().map(|s| s.hosts.len()).unwrap_or(0);
        if host_n == 0 {
            self.hosts_cursor = 0;
            self.hosts_scroll = 0;
        } else {
            if self.hosts_cursor >= host_n {
                self.hosts_cursor = host_n - 1;
            }
            if self.hosts_scroll >= host_n {
                self.hosts_scroll = host_n - 1;
            }
        }
        let gpu_n = self.filtered_gpus().len();
        if gpu_n == 0 {
            self.gpu_scroll = 0;
        } else if self.gpu_scroll >= gpu_n {
            self.gpu_scroll = gpu_n - 1;
        }
    }

    pub fn color_for_user(&self, user: &str) -> Color {
        if user == OTHER_USER {
            return OTHER_COLOR;
        }
        self.user_colors
            .get(user)
            .copied()
            .unwrap_or(Color::White)
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ChartKind {
    GpuMemory,
    Cpu,
    Memory,
}

impl ChartKind {
    pub const ALL: [ChartKind; 3] = [ChartKind::GpuMemory, ChartKind::Cpu, ChartKind::Memory];

    pub const fn index(self) -> usize {
        match self {
            ChartKind::GpuMemory => 0,
            ChartKind::Cpu => 1,
            ChartKind::Memory => 2,
        }
    }
}

/// A region that scrolls with the mouse wheel.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Pane {
    Hosts,
    Gpu,
    Legend(ChartKind),
}

fn offset_by(pos: usize, delta: isize, max: usize) -> usize {
    pos.saturating_add_signed(delta).min(max)
}

#[derive(Default)]
pub struct VisibleRows {
    pub hosts: usize,
    pub gpus: usize,
    pub hosts_area: Rect,
    /// Clickable header cell of each hosts table column.
    pub host_header: Vec<(Rect, HostSort)>,
    pub gpu_area: Rect,
    /// Area and visible row count of each user-chart legend.
    pub legends: [(Rect, usize); 3],
    /// Whole panel of each user chart, indexed by [`ChartKind::index`].
    pub charts: [Rect; 3],
}

impl VisibleRows {
    /// Which scrollable pane, if any, covers the terminal cell `(col, row)`.
    pub fn pane_at(&self, col: u16, row: u16) -> Option<Pane> {
        let pos = Position::new(col, row);
        if self.hosts_area.contains(pos) {
            return Some(Pane::Hosts);
        }
        if self.gpu_area.contains(pos) {
            return Some(Pane::Gpu);
        }
        ChartKind::ALL
            .into_iter()
            .find(|k| self.legends[k.index()].0.contains(pos))
            .map(Pane::Legend)
    }
}

pub fn draw(frame: &mut Frame, app: &App) -> VisibleRows {
    if let View::Host(instance) = &app.view {
        draw_host_page(frame, app, instance);
        return VisibleRows::default();
    }
    let area = frame.area();
    let chunks = Layout::default()
        .direction(Direction::Vertical)
        .constraints([
            Constraint::Length(1), // header
            Constraint::Min(6),    // body
            Constraint::Length(1), // status
        ])
        .split(area);

    draw_header(frame, chunks[0], app, " Workstation Monitor ");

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

    let (hosts_visible, host_header) = draw_hosts(frame, left[0], app);
    let (gpus_visible, hovered) = draw_gpu_section(frame, left[1], app);
    let (charts, legends) = draw_user_charts(frame, cols[1], app);
    draw_status(frame, chunks[2], app);
    if let (Some(seg), Some((col, row))) = (hovered, app.mouse) {
        draw_gpu_tooltip(frame, app, seg, col, row);
    }

    VisibleRows {
        hosts: hosts_visible,
        gpus: gpus_visible,
        hosts_area: left[0],
        host_header,
        gpu_area: left[1],
        legends,
        charts,
    }
}

fn draw_header(frame: &mut Frame, area: Rect, app: &App, title: &str) {
    let refresh = match app.last_refresh {
        Some(t) => format!(
            "refreshed {} / {}s",
            t.format("%H:%M:%S"),
            app.refresh_secs
        ),
        None => "connecting…".to_string(),
    };
    // trailing space after refresh
    let used = (Span::raw(title).width() + Span::raw(&refresh).width() + 1) as u16;
    let pad = area.width.saturating_sub(used) as usize;
    let line = Line::from(vec![
        Span::styled(
            title.to_string(),
            Style::default()
                .fg(Color::Cyan)
                .add_modifier(Modifier::BOLD),
        ),
        Span::raw(" ".repeat(pad)),
        Span::styled(refresh, Style::default().fg(Color::DarkGray)),
        Span::raw(" "),
    ]);
    frame.render_widget(Paragraph::new(line), area);
}

const HOST_MARK_W: usize = 3; // "[x]" / "[ ]"
const HOST_NAME_W: usize = 12;
const HOST_LOAD_W: usize = 8;
const HOST_UPTIME_W: usize = 8;
/// Spaces before CPU / Mem / Load / Uptime columns (mark+name already included).
const HOST_GAPS: usize = 4;
/// Minimum width for one progress column (bar + " 100%").
const HOST_BAR_COL_MIN: usize = 16;

fn host_col_widths(area_width: u16) -> (usize, usize) {
    let fixed = HOST_MARK_W + 1 + HOST_NAME_W + HOST_GAPS + HOST_LOAD_W + HOST_UPTIME_W;
    let avail = (area_width as usize).saturating_sub(fixed);
    let each = (avail / 2).max(HOST_BAR_COL_MIN);
    (each, each)
}

/// Hosts table columns after the selection mark: sort key, header label,
/// width, and whether the column is right-aligned.
fn host_columns(cpu_w: usize, mem_w: usize) -> [(HostSort, &'static str, usize, bool); 5] {
    [
        (HostSort::Hostname, "Hostname", HOST_NAME_W, false),
        (HostSort::Cpu, "CPU", cpu_w, false),
        (HostSort::Mem, "Mem", mem_w, false),
        (HostSort::Load, "Load 1m", HOST_LOAD_W, true),
        (HostSort::Uptime, "Uptime", HOST_UPTIME_W, true),
    ]
}

/// Draws the hosts table; returns the visible row count and the header cells.
fn draw_hosts(frame: &mut Frame, area: Rect, app: &App) -> (usize, Vec<(Rect, HostSort)>) {
    let focused = app.focus == Focus::Hosts;
    let title = if app.selected_hosts.is_empty() {
        " HOSTS ".to_string()
    } else {
        format!(" HOSTS ({}/{}) ", app.selected_hosts.len(),
            app.snapshot.as_ref().map(|s| s.hosts.len()).unwrap_or(0))
    };
    let block = panel(panel_title(title), focused);
    let inner = block.inner(area);
    frame.render_widget(block, area);

    if inner.height == 0 {
        return (0, Vec::new());
    }

    let row_budget = inner.height.saturating_sub(1) as usize;
    let hosts = app
        .snapshot
        .as_ref()
        .map(|s| s.hosts.as_slice())
        .unwrap_or(&[]);
    let (content, track) = split_scrollbar(inner, hosts.len() > row_budget);

    let (cpu_w, mem_w) = host_col_widths(content.width);

    let bold = Style::default().add_modifier(Modifier::BOLD);
    let mut header = vec![Span::styled(" ".repeat(HOST_MARK_W + 1), bold)];
    let mut header_cells = Vec::new();
    let mut x = content.x + (HOST_MARK_W + 1) as u16;
    for (i, (key, label, width, right)) in host_columns(cpu_w, mem_w).into_iter().enumerate() {
        if i > 0 {
            header.push(Span::raw(" "));
            x += 1;
        }
        // The arrow goes on the padded side so it fits within the column.
        let text = match (app.host_sort == key, app.host_sort_desc, right) {
            (false, ..) => label.to_string(),
            (true, desc, true) => format!("{}{label}", if desc { "▼" } else { "▲" }),
            (true, desc, false) => format!("{label}{}", if desc { "▼" } else { "▲" }),
        };
        let text = if right {
            format!("{text:>width$}")
        } else {
            format!("{text:<width$}")
        };
        let style = if app.host_sort == key { bold.fg(Color::Cyan) } else { bold };
        header.push(Span::styled(text, style));
        let cell = Rect::new(x, content.y, width as u16, 1).intersection(content);
        header_cells.push((cell, key));
        x += width as u16;
    }

    let mut lines: Vec<Line> = vec![Line::from(header)];

    if hosts.is_empty() {
        lines.push(Line::from(Span::styled(
            "  (no hosts)",
            Style::default().fg(Color::DarkGray),
        )));
    } else {
        let end = (app.hosts_scroll + row_budget).min(hosts.len());
        for (i, host) in hosts[app.hosts_scroll..end].iter().enumerate() {
            let idx = app.hosts_scroll + i;
            let selected = app.selected_hosts.contains(&host.instance);
            let cursor = focused && idx == app.hosts_cursor;
            lines.push(host_line(host, selected, cursor, cpu_w, mem_w));
        }
    }

    frame.render_widget(Paragraph::new(lines), content);
    if let Some(track) = track {
        // Skip the header row so the track spans only the host rows.
        let track = Rect { y: track.y + 1, height: row_budget as u16, ..track };
        draw_vscroll(frame, track, hosts.len(), row_budget, app.hosts_scroll);
    }
    (row_budget, header_cells)
}

fn host_line(
    host: &Host,
    selected: bool,
    cursor: bool,
    cpu_w: usize,
    mem_w: usize,
) -> Line<'static> {
    let mark = if selected { "[x]" } else { "[ ]" };
    let mark_style = if selected {
        Style::default().fg(Color::Cyan)
    } else {
        Style::default().fg(Color::DarkGray)
    };

    let name = if host.up {
        format!("{:<width$}", truncate(&host.hostname, HOST_NAME_W), width = HOST_NAME_W)
    } else {
        format!(
            "{:<width$}↓",
            truncate(&host.hostname, HOST_NAME_W.saturating_sub(1)),
            width = HOST_NAME_W.saturating_sub(1)
        )
    };
    let mut name_style = if host.up {
        Style::default()
    } else {
        Style::default().fg(Color::Red).add_modifier(Modifier::DIM)
    };
    if cursor {
        name_style = name_style
            .fg(Color::Black)
            .bg(Color::Cyan)
            .add_modifier(Modifier::BOLD);
    }


    let load = if host.up {
        host.load_1
            .map(format::load)
            .unwrap_or_else(|| "-".into())
    } else {
        "-".into()
    };
    let load_style = match (host.up, host.load_1, host.cpu_count) {
        (true, Some(l), Some(n)) if n > 0.0 && l > 1.5 * n => Style::default().fg(Color::Red),
        (true, Some(l), Some(n)) if n > 0.0 && l > n => Style::default().fg(Color::Yellow),
        _ => Style::default(),
    };
    let uptime = if host.up {
        host.uptime_seconds
            .map(format::uptime)
            .unwrap_or_else(|| "-".into())
    } else {
        "-".into()
    };

    let mut spans = vec![
        Span::styled(format!("{mark} "), mark_style),
        Span::styled(name, name_style),
        Span::raw(" "),
    ];
    spans.extend(progress_bar(
        host.up.then_some(host.cpu_percent).flatten(),
        cpu_w,
    ));
    spans.push(Span::raw(" "));
    spans.extend(progress_bar(
        host.up.then_some(host.mem_percent).flatten(),
        mem_w,
    ));
    spans.push(Span::raw(" "));
    spans.push(Span::styled(
        format!("{load:>width$}", width = HOST_LOAD_W),
        load_style,
    ));
    spans.push(Span::raw(format!(" {uptime:>width$}", width = HOST_UPTIME_W)));
    Line::from(spans)
}

/// Renders a bar plus percentage padded to `col_width`. The empty track is a
/// bg colour rather than a shade glyph so partial cells blend into it.
fn progress_bar(value: Option<f64>, col_width: usize) -> Vec<Span<'static>> {
    // Reserve room for " 100%" (or " -"); bar fills the rest.
    let pct_w = 5usize; // leading space + up to 4 chars ("100%")
    let bar_w = col_width.saturating_sub(pct_w).max(PROGRESS_WIDTH.min(col_width));
    let track = Style::default().bg(FREE_COLOR);

    let Some(v) = value else {
        return vec![
            Span::styled(" ".repeat(bar_w), track),
            Span::styled(
                format!("{:<w$}", " -", w = col_width.saturating_sub(bar_w)),
                Style::default().fg(Color::DarkGray),
            ),
        ];
    };
    let v = v.clamp(0.0, 100.0);
    let color = if v >= 90.0 {
        Color::Red
    } else if v >= 70.0 {
        Color::Yellow
    } else {
        Color::Green
    };
    let units = ((v / 100.0) * (bar_w * 8) as f64).round() as usize;
    let units = units.min(bar_w * 8);
    let (full, rem) = (units / 8, units % 8);

    let mut filled = BAR_FILL.to_string().repeat(full);
    if rem > 0 {
        filled.push(BAR_EIGHTHS[rem]);
    }
    let empty = bar_w - full - usize::from(rem > 0);
    vec![
        Span::styled(filled, track.fg(color)),
        Span::styled(" ".repeat(empty), track),
        Span::styled(
            format!(
                "{:<w$}",
                format!(" {}", format::percent_int(v)),
                w = col_width.saturating_sub(bar_w)
            ),
            Style::default().fg(color),
        ),
    ]
}

/// Draws the GPU pane; returns the visible row count and the bar segment
/// under the mouse, if any.
fn draw_gpu_section<'a>(
    frame: &mut Frame,
    area: Rect,
    app: &'a App,
) -> (usize, Option<&'a Segment>) {
    let focused = app.focus == Focus::Gpu;
    let block = panel(panel_title(" GPU ".into()), focused);
    let inner = block.inner(area);
    frame.render_widget(block, area);

    if inner.height < 2 {
        return (0, None);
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

    let gpu_n = app.filtered_gpus().len();
    let (chart, track) = split_scrollbar(parts[0], gpu_n > parts[0].height as usize);
    let (gpus_visible, hovered) = draw_gpu_chart(frame, chart, app);
    if let Some(track) = track {
        draw_vscroll(frame, track, gpu_n, gpus_visible, app.gpu_scroll);
    }
    draw_x_axis(frame, parts[1], app, chart);
    draw_legend(frame, parts[2], app);
    (gpus_visible, hovered)
}

/// Draws the bars; returns the visible row count and the segment under the mouse.
fn draw_gpu_chart<'a>(
    frame: &mut Frame,
    area: Rect,
    app: &'a App,
) -> (usize, Option<&'a Segment>) {
    let gpus = app.filtered_gpus();

    if gpus.is_empty() {
        frame.render_widget(
            Paragraph::new(Span::styled(
                "  (no GPUs)",
                Style::default().fg(Color::DarkGray),
            )),
            area,
        );
        return (0, None);
    }

    let label_w = gpu_label_width(&gpus);
    let free_w = 12usize;
    let gap = 1usize;
    let bar_w = (area.width as usize)
        .saturating_sub(label_w + free_w + gap * 2)
        .max(4);
    let (axis_max, _) = gpu_axis(app.filtered_max_gpu_total(), bar_w);

    let row_budget = area.height as usize;
    let end = (app.gpu_scroll + row_budget).min(gpus.len());
    let mut lines = Vec::new();

    for gpu in &gpus[app.gpu_scroll..end] {
        lines.push(gpu_line(gpu, app, label_w, bar_w, free_w, axis_max));
    }

    frame.render_widget(Paragraph::new(lines), area);

    let bar_x = area.x + (label_w + gap) as u16;
    let hovered = app.mouse.and_then(|(col, row)| {
        if !area.contains(Position::new(col, row)) || col < bar_x {
            return None;
        }
        let gpu = *gpus.get(app.gpu_scroll + (row - area.y) as usize)?;
        // Sample the middle of the cell so a shared cell picks its majority owner.
        let unit = (col - bar_x) as usize * 8 + 4;
        let seg = unit_owners(gpu, bar_w * 8, axis_max).get(unit).copied().flatten()?;
        Some(seg)
    });
    (row_budget, hovered)
}

fn gpu_label_width(gpus: &[&GpuBar]) -> usize {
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
    let owners: Vec<Option<Color>> = unit_owners(gpu, bar_w * 8, max_total)
        .iter()
        .map(|seg| seg.map(|s| app.color_for_user(&s.user)))
        .collect();
    let bar_units = owners.len();

    let mut spans = vec![Span::raw(label), Span::raw(" ")];
    let mut run = String::new();
    let mut run_style = Style::default();
    for cell in owners.chunks(8) {
        let (ch, style) = gpu_cell(cell);
        if style != run_style && !run.is_empty() {
            spans.push(Span::styled(std::mem::take(&mut run), run_style));
        }
        run_style = style;
        run.push(ch);
    }
    if !run.is_empty() {
        spans.push(Span::styled(run, run_style));
    }

    let pad = bar_w.saturating_sub(bar_units.div_ceil(8));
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

/// Owner of each eighth-cell unit of `gpu`'s bar, out of `total_units` for
/// `max_total` bytes: Some(segment) for a user, None for free.
fn unit_owners(gpu: &GpuBar, total_units: usize, max_total: f64) -> Vec<Option<&Segment>> {
    let to_units = |bytes: f64| ((bytes / max_total) * total_units as f64).round() as usize;
    let bar_units = to_units(gpu.total_bytes).clamp(1, total_units);
    let mut owners = Vec::with_capacity(bar_units);
    let mut cum = 0.0;
    for seg in &gpu.segments {
        cum += seg.bytes;
        let end = to_units(cum).min(bar_units);
        while owners.len() < end {
            owners.push(Some(seg));
        }
    }
    owners.resize(bar_units, None);
    owners
}

/// Small box beside the mouse naming the hovered segment's user and usage.
fn draw_gpu_tooltip(frame: &mut Frame, app: &App, seg: &Segment, col: u16, row: u16) {
    let color = app.color_for_user(&seg.user);
    let lines = vec![Line::from(vec![
        Span::styled(
            seg.user.clone(),
            Style::default().fg(color).add_modifier(Modifier::BOLD),
        ),
        Span::raw(format!("   {}", format::bytes(seg.bytes))),
    ])];
    let content_w = lines.iter().map(Line::width).max().unwrap_or(0) as u16;
    let screen = frame.area();
    let w = (content_w + 2).min(screen.width);
    let h = (lines.len() as u16 + 2).min(screen.height);
    // Below-right of the cursor, flipped to the other side near an edge.
    let x = if col + 2 + w <= screen.right() { col + 2 } else { col.saturating_sub(w + 1) };
    let y = if row + 1 + h <= screen.bottom() { row + 1 } else { row.saturating_sub(h) };
    let area = Rect::new(x, y, w, h);
    let block = Block::default()
        .borders(Borders::ALL)
        .border_style(Style::default().fg(Color::Gray));
    frame.render_widget(Clear, area);
    frame.render_widget(Paragraph::new(lines).block(block), area);
}

/// Renders one bar cell from up to 8 unit owners: the leading owner is drawn
/// as a partial block in fg, and whatever follows it shows through as bg.
fn gpu_cell(cell: &[Option<Color>]) -> (char, Style) {
    let lead = cell[0];
    let k = cell.iter().take_while(|&&o| o == lead).count();
    let Some(fg) = lead else {
        return if k * 2 >= 8 {
            (' ', Style::default().bg(FREE_COLOR))
        } else {
            (' ', Style::default())
        };
    };
    if k == 8 {
        return (BAR_FILL, Style::default().fg(fg));
    }
    let mut style = Style::default().fg(fg);
    if let Some(&next) = cell.get(k..).and_then(|rest| rest.last()) {
        style = style.bg(next.unwrap_or(FREE_COLOR));
    }
    (BAR_EIGHTHS[k], style)
}

/// Reserves the rightmost column of `area` for a scrollbar when `overflow`.
fn split_scrollbar(area: Rect, overflow: bool) -> (Rect, Option<Rect>) {
    if !overflow || area.width < 2 {
        return (area, None);
    }
    let content = Rect { width: area.width - 1, ..area };
    let track = Rect { x: area.right() - 1, width: 1, ..area };
    (content, Some(track))
}

/// Draws a vertical scrollbar in `track` when `total` rows exceed `visible`.
fn draw_vscroll(frame: &mut Frame, track: Rect, total: usize, visible: usize, offset: usize) {
    if visible == 0 || total <= visible || track.height == 0 {
        return;
    }
    let mut state = ScrollbarState::new(total - visible + 1)
        .viewport_content_length(visible)
        .position(offset);
    let bar = Scrollbar::new(ScrollbarOrientation::VerticalRight)
        .begin_symbol(None)
        .end_symbol(None)
        .track_symbol(Some("▕"))
        .track_style(Style::default().fg(Color::DarkGray))
        .thumb_symbol("▐")
        .thumb_style(Style::default().fg(Color::DarkGray));
    frame.render_stateful_widget(bar, track, &mut state);
}

fn draw_x_axis(frame: &mut Frame, area: Rect, app: &App, chart_area: Rect) {
    let max_total = app.filtered_max_gpu_total();
    if max_total <= 0.0 {
        frame.render_widget(Paragraph::new(""), area);
        return;
    }
    let gpus = app.filtered_gpus();
    let label_w = gpu_label_width(&gpus);
    let free_w = 12usize;
    let bar_w = (chart_area.width as usize)
        .saturating_sub(label_w + free_w + 2)
        .max(4);
    let (axis_max, step) = gpu_axis(max_total, bar_w);

    let ticks = (axis_max / step).round() as usize;
    let mut axis = " ".repeat(label_w + 1);
    let mut positions: Vec<(usize, String)> = Vec::new();
    for i in 0..=ticks {
        let frac = i as f64 / ticks as f64;
        let label = format::bytes_axis(step * i as f64);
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

/// GPU axis bound and tick step for `max_total` bytes: 12 GiB ticks, or
/// 24 GiB (doubling further if still needed) when labels would crowd `bar_w`.
/// The bound is a whole number of steps so ticks line up with bar cells.
fn gpu_axis(max_total: f64, bar_w: usize) -> (f64, f64) {
    const GIB: f64 = 1024.0 * 1024.0 * 1024.0;
    let mut step = 12.0 * GIB;
    loop {
        let n = (max_total / step).ceil().max(1.0);
        // Widest label plus one space of separation.
        let label_w = format::bytes_axis(n * step).len() + 1;
        if n <= 1.0 || bar_w as f64 / n >= label_w as f64 {
            return (n * step, step);
        }
        step *= 2.0;
    }
}

fn legend_height(app: &App, width: u16) -> u16 {
    legend_lines(app, width).len().max(1) as u16
}

fn legend_items(app: &App) -> Vec<(String, Color)> {
    let mut items = Vec::new();
    for user in app.filtered_gpu_users() {
        items.push((user.clone(), app.color_for_user(&user)));
    }
    items.push(("Free".into(), FREE_COLOR));
    items
}

fn draw_legend(frame: &mut Frame, area: Rect, app: &App) {
    frame.render_widget(Paragraph::new(legend_lines(app, area.width)), area);
}

/// Packs legend items into lines no wider than `width`, wrapping between
/// items so a single entry is never split.
fn legend_lines(app: &App, width: u16) -> Vec<Line<'static>> {
    let width = width as usize;
    let mut lines: Vec<Line> = Vec::new();
    let mut spans: Vec<Span> = Vec::new();
    let mut used = 0usize;
    for (name, color) in legend_items(app) {
        let swatch = Span::styled("■ ", Style::default().fg(color));
        let label = Span::raw(name);
        let need = swatch.width() + label.width();
        if used > 0 && used + 2 + need > width {
            lines.push(Line::from(std::mem::take(&mut spans)));
            used = 0;
        }
        if used > 0 {
            spans.push(Span::raw("  "));
            used += 2;
        }
        spans.push(swatch);
        spans.push(label);
        used += need;
    }
    if !spans.is_empty() {
        lines.push(Line::from(spans));
    }
    lines
}

fn draw_status(frame: &mut Frame, area: Rect, app: &App) {
    let line = if let Some(err) = &app.error {
        Line::from(Span::styled(
            format!(" error: {err}   q quit "),
            Style::default().fg(Color::Red),
        ))
    } else if app.focus == Focus::Hosts {
        Line::from(Span::raw(
            " Tab/S-Tab focus  ↑↓ move  Space select  Enter details  a all  q quit ",
        ))
    } else {
        Line::from(Span::raw(" Tab/S-Tab focus  ↑↓ scroll  q quit "))
    };
    frame.render_widget(Paragraph::new(line), area);
}

#[derive(Clone, Copy)]
enum SeriesFmt {
    Bytes,
    CpuPercent,
}

/// Returns each legend's area and visible row count, indexed by [`ChartKind::index`].
/// Also returns each panel's area, indexed by [`ChartKind::index`].
fn draw_user_charts(frame: &mut Frame, area: Rect, app: &App) -> ([Rect; 3], [(Rect, usize); 3]) {
    let panels = Layout::default()
        .direction(Direction::Vertical)
        .constraints([
            Constraint::Ratio(1, 3),
            Constraint::Ratio(1, 3),
            Constraint::Ratio(1, 3),
        ])
        .split(area);

    let range = app
        .snapshot
        .as_ref()
        .map(|s| s.charts.range_secs)
        .unwrap_or(3600.0);

    let mut charts = [Rect::default(); 3];
    let mut legends = [(Rect::default(), 0); 3];
    for (panel, kind) in panels.iter().zip(ChartKind::ALL) {
        let series = app.filtered_chart_series(kind);
        charts[kind.index()] = *panel;
        legends[kind.index()] = draw_series_panel(frame, *panel, kind, &series, range, app);
    }
    (charts, legends)
}

fn draw_series_panel(
    frame: &mut Frame,
    area: Rect,
    kind: ChartKind,
    series: &[UserSeries],
    range_secs: f64,
    app: &App,
) -> (Rect, usize) {
    let (title, fmt) = match kind {
        ChartKind::GpuMemory => (" GPU memory used ", SeriesFmt::Bytes),
        ChartKind::Cpu => (" CPU ", SeriesFmt::CpuPercent),
        ChartKind::Memory => (" Memory ", SeriesFmt::Bytes),
    };
    let block = panel(panel_title(title.into()), app.focus == Focus::Chart(kind));
    let inner = block.inner(area);
    frame.render_widget(block, area);

    if inner.width < 10 || inner.height < 3 {
        return (Rect::default(), 0);
    }

    let parts = Layout::default()
        .direction(Direction::Horizontal)
        .constraints([
            Constraint::Min(20),
            Constraint::Length(1), // padding between chart and legend
            Constraint::Length(21),
        ])
        .split(inner);

    let legend = parts[2];
    let scroll = legend_scroll_clamped(app.legend_scroll[kind.index()], series.len(), legend);
    // A legend row under the mouse highlights that user's line. Row 0 is the header.
    let hovered = app.mouse.and_then(|(col, row)| {
        if !legend.contains(Position::new(col, row)) || row == legend.y {
            return None;
        }
        series
            .get(scroll + (row - legend.y - 1) as usize)
            .map(|s| s.user.as_str())
    });

    draw_series_chart(frame, parts[0], series, range_secs, app, fmt, hovered);
    let visible = draw_series_legend(frame, legend, series, scroll, app, fmt, hovered);
    (legend, visible)
}

/// Legend scroll offset clamped so the last page stays full.
fn legend_scroll_clamped(scroll: usize, len: usize, area: Rect) -> usize {
    let visible = area.height.saturating_sub(1) as usize;
    scroll.min(len.saturating_sub(visible))
}

fn draw_series_chart(
    frame: &mut Frame,
    area: Rect,
    series: &[UserSeries],
    range_secs: f64,
    app: &App,
    fmt: SeriesFmt,
    hovered: Option<&str>,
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
    // Nice integer-friendly upper bound, no headroom, so e.g. a 1960% peak
    // gets a 2000% axis rather than 2500%.
    y_max = match fmt {
        SeriesFmt::Bytes => format::nice_bytes_ceil(y_max),
        SeriesFmt::CpuPercent => format::nice_ceil(y_max),
    };

    // With a hovered user, dim everyone else and draw the hovered line last
    // so it sits on top.
    let mut ordered: Vec<&UserSeries> = series.iter().collect();
    if let Some(user) = hovered {
        ordered.sort_by_key(|s| s.user == user);
    }
    let datasets: Vec<Dataset> = ordered
        .into_iter()
        .map(|s| {
            let color = match hovered {
                Some(user) if user != s.user => Color::DarkGray,
                _ => app.color_for_user(&s.user),
            };
            Dataset::default()
                .name(s.user.as_str())
                .marker(symbols::Marker::Braille)
                .graph_type(GraphType::Line)
                .style(Style::default().fg(color))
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

/// Draws the legend from row `scroll`; returns how many series rows fit.
fn draw_series_legend(
    frame: &mut Frame,
    area: Rect,
    series: &[UserSeries],
    scroll: usize,
    app: &App,
    fmt: SeriesFmt,
    hovered: Option<&str>,
) -> usize {
    let visible = area.height.saturating_sub(1) as usize;
    let (content, track) = split_scrollbar(area, series.len() > visible);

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

    for s in series.iter().skip(scroll).take(visible) {
        let last = match fmt {
            SeriesFmt::Bytes => format::bytes(s.last),
            SeriesFmt::CpuPercent => format::cpu_percent(s.last),
        };
        let color = app.color_for_user(&s.user);
        let line = Line::from(vec![
            Span::styled("■ ", Style::default().fg(color)),
            Span::styled(
                format!("{:<10}", truncate(&s.user, 10)),
                Style::default().fg(color),
            ),
            Span::raw(format!("{last:>8}")),
        ]);
        lines.push(if hovered == Some(s.user.as_str()) {
            line.patch_style(Style::default().add_modifier(Modifier::BOLD | Modifier::REVERSED))
        } else {
            line
        });
    }

    frame.render_widget(Paragraph::new(lines), content);
    if let Some(track) = track {
        let track = Rect { y: track.y + 1, height: visible as u16, ..track };
        draw_vscroll(frame, track, series.len(), visible, scroll);
    }
    visible
}

const NET_RX_COLOR: Color = Color::Green;
const NET_TX_COLOR: Color = Color::Cyan;
const LOAD_REF_COLOR: Color = Color::DarkGray;

/// Full-screen history of one host: CPU, load, memory, swap and network.
fn draw_host_page(frame: &mut Frame, app: &App, instance: &str) {
    let chunks = Layout::default()
        .direction(Direction::Vertical)
        .constraints([
            Constraint::Length(1),
            Constraint::Min(6),
            Constraint::Length(1),
        ])
        .split(frame.area());

    let hostname = app
        .snapshot
        .as_ref()
        .and_then(|s| s.hosts.iter().find(|h| h.instance == instance))
        .map_or(instance, |h| h.hostname.as_str());
    draw_header(frame, chunks[0], app, &format!(" Workstation Monitor › {hostname} "));
    draw_host_status(frame, chunks[2], app);

    let detail = match &app.detail {
        Some(d) if d.instance == instance => d,
        _ => {
            frame.render_widget(
                Paragraph::new(Span::styled("  loading…", Style::default().fg(Color::DarkGray))),
                chunks[1],
            );
            return;
        }
    };

    let rows = Layout::default()
        .direction(Direction::Vertical)
        .constraints([
            Constraint::Ratio(1, 3),
            Constraint::Ratio(1, 3),
            Constraint::Ratio(1, 3),
        ])
        .split(chunks[1]);
    let halves = |r: Rect| {
        Layout::default()
            .direction(Direction::Horizontal)
            .constraints([Constraint::Percentage(50), Constraint::Percentage(50)])
            .split(r)
    };
    let top = halves(rows[0]);
    let mid = halves(rows[1]);
    let range = detail.range_secs;

    let cpu_last = last_value(&detail.cpu_percent);
    draw_metric_chart(
        frame,
        top[0],
        titled("CPU", cpu_last.map(format::percent_int)),
        &[(Color::Green, &detail.cpu_percent)],
        range,
        100.0,
        |v| format!("{v:.0}%"),
    );

    let load_last = last_value(&detail.load_1);
    let load_value = load_last.map(|l| match detail.cpu_count {
        Some(n) => format!("{} / {n:.0} cores", format::load(l)),
        None => format::load(l),
    });
    let load_ref: Vec<(f64, f64)> = detail
        .cpu_count
        .map(|n| vec![(0.0, n), (range, n)])
        .unwrap_or_default();
    let load_max = series_max(&detail.load_1).max(detail.cpu_count.unwrap_or(0.0));
    draw_metric_chart(
        frame,
        top[1],
        titled("Load 1m", load_value),
        &[(LOAD_REF_COLOR, &load_ref), (Color::Yellow, &detail.load_1)],
        range,
        format::nice_ceil(load_max * 1.05),
        |v| format!("{v:.0}"),
    );

    draw_capacity_chart(frame, mid[0], "Memory", &detail.mem_used, detail.mem_total, Color::Magenta, range);
    draw_capacity_chart(frame, mid[1], "Swap", &detail.swap_used, detail.swap_total, Color::Red, range);

    let mut net_title = vec![Span::styled(" Network ", TITLE_NAME_STYLE)];
    for (arrow, color, points) in [
        ("↓ rx", NET_RX_COLOR, &detail.net_rx),
        ("↑ tx", NET_TX_COLOR, &detail.net_tx),
    ] {
        let v = last_value(points).map_or_else(|| "-".into(), format::rate);
        net_title.push(Span::styled(
            format!(" {arrow} {v} "),
            Style::new().fg(color).add_modifier(Modifier::BOLD),
        ));
    }
    let net_max = series_max(&detail.net_rx).max(series_max(&detail.net_tx));
    draw_metric_chart(
        frame,
        rows[2],
        Line::from(net_title),
        &[(NET_RX_COLOR, &detail.net_rx), (NET_TX_COLOR, &detail.net_tx)],
        range,
        format::nice_bytes_ceil(net_max * 1.05).max(1024.0),
        |v| format!("{}/s", format::bytes_axis(v)),
    );
}

/// Used-bytes chart scaled to the host's total, e.g. memory or swap.
fn draw_capacity_chart(
    frame: &mut Frame,
    area: Rect,
    name: &str,
    used: &[(f64, f64)],
    total: Option<f64>,
    color: Color,
    range_secs: f64,
) {
    let value = match (last_value(used), total) {
        (_, Some(t)) if t <= 0.0 => Some("none".to_string()),
        (Some(u), Some(t)) => Some(format!(
            "{} / {} ({})",
            format::bytes(u),
            format::bytes(t),
            format::percent_int(u / t * 100.0)
        )),
        (Some(u), None) => Some(format::bytes(u)),
        (None, _) => None,
    };
    let y_max = total
        .filter(|t| *t > 0.0)
        .unwrap_or_else(|| format::nice_bytes_ceil(series_max(used) * 1.05))
        .max(1.0);
    draw_metric_chart(
        frame,
        area,
        titled(name, value),
        &[(color, used)],
        range_secs,
        y_max,
        format::bytes_axis,
    );
}

fn titled(name: &str, value: Option<String>) -> Line<'static> {
    Line::from(vec![
        Span::styled(format!(" {name} "), TITLE_NAME_STYLE),
        Span::styled(
            format!("{} ", value.unwrap_or_else(|| "-".into())),
            Style::new().fg(Color::White).add_modifier(Modifier::BOLD),
        ),
    ])
}

fn last_value(points: &[(f64, f64)]) -> Option<f64> {
    points.last().map(|(_, v)| *v)
}

fn series_max(points: &[(f64, f64)]) -> f64 {
    points.iter().map(|(_, v)| *v).fold(0.0, f64::max)
}

/// Bordered line chart over the last `range_secs`, y from 0 to `y_max`.
fn draw_metric_chart(
    frame: &mut Frame,
    area: Rect,
    title: Line<'static>,
    lines: &[(Color, &[(f64, f64)])],
    range_secs: f64,
    y_max: f64,
    y_label: impl Fn(f64) -> String,
) {
    let block = panel(title, false);
    let inner = block.inner(area);
    frame.render_widget(block, area);

    if lines.iter().all(|(_, p)| p.is_empty()) {
        frame.render_widget(
            Paragraph::new(Span::styled("no data", Style::default().fg(Color::DarkGray))),
            inner,
        );
        return;
    }

    let datasets: Vec<Dataset> = lines
        .iter()
        .map(|(color, points)| {
            Dataset::default()
                .marker(symbols::Marker::Braille)
                .graph_type(GraphType::Line)
                .style(Style::default().fg(*color))
                .data(points)
        })
        .collect();
    let axis_style = Style::default().fg(Color::DarkGray);
    let chart = Chart::new(datasets)
        .x_axis(
            Axis::default()
                .title("min")
                .bounds([0.0, range_secs.max(1.0)])
                .labels(["60", "30", "0"])
                .style(axis_style),
        )
        .y_axis(
            Axis::default()
                .bounds([0.0, y_max])
                .labels([y_label(0.0), y_label(y_max / 2.0), y_label(y_max)])
                .labels_alignment(Alignment::Right)
                .style(axis_style),
        );
    frame.render_widget(chart, inner);
}

fn draw_host_status(frame: &mut Frame, area: Rect, app: &App) {
    let line = if let Some(err) = &app.error {
        Line::from(Span::styled(
            format!(" error: {err}   Esc back  q quit "),
            Style::default().fg(Color::Red),
        ))
    } else {
        Line::from(Span::raw(" Esc back  ↑↓ prev/next host  q quit "))
    };
    frame.render_widget(Paragraph::new(line), area);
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
