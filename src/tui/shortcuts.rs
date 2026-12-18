//! A keyboard guide that remains usable in a phone terminal or a short split.
use super::text::{clip_line, slice_visible, visible_length, wrap_ranges, Palette};

type Group<'a> = (&'a str, &'a [(&'a str, &'a str)]);
const GROUPS: &[Group<'_>] = &[
    (
        "COMPOSE",
        &[
            ("Enter", "Send a message; steer while working"),
            ("Shift+Enter", "New line (also Ctrl+J)"),
            ("Tab", "Queue a message while working"),
            ("Alt+↑", "Edit the last queued message"),
            ("Ctrl+U/K/W/Y", "Cut to start, end or word; paste cut text"),
            ("Ctrl+G", "Open the draft in your editor"),
            ("/  @  $", "Commands, files and skills"),
        ],
    ),
    (
        "NAVIGATE",
        &[
            ("↑ / ↓", "Recall earlier prompts"),
            ("Ctrl+R / Ctrl+S", "Search prompt history"),
            ("Ctrl+A / Ctrl+E", "Jump to line start or end"),
            ("Alt+B / Alt+F", "Move by word"),
            ("Ctrl+T", "Open or close the transcript"),
            ("Ctrl+O", "Copy a selection"),
        ],
    ),
    (
        "SESSION",
        &[
            ("Shift+Tab", "Cycle session mode"),
            ("Alt+. / Alt+,", "Raise or lower reasoning effort"),
            ("Esc", "Interrupt a running turn"),
            ("Esc twice", "Edit the previous prompt when idle"),
            ("Ctrl+C twice", "Quit from an idle prompt"),
        ],
    ),
];

pub(super) fn page_size(rows: usize) -> usize {
    rows.saturating_sub(2).max(1)
}

/// Returns a frame and clamps the scroll offset after a resize. Only called with the guide open.
pub(super) fn frame(cols: usize, rows: usize, offset: &mut usize, p: &Palette) -> Vec<String> {
    let mut content = Vec::new();
    let key_cols = 18;
    for &(heading, items) in GROUPS {
        if !content.is_empty() && rows >= 9 {
            content.push(String::new());
        }
        content.push(format!("{}{}{}", p.brand_bold, slice_visible(heading, cols), p.reset));
        for &(key, description) in items {
            // At phone widths avoid a mostly-empty key column. Wrap complete descriptions;
            // small screens must not make controls undiscoverable.
            let indent = if cols >= 52 { key_cols } else { 2.min(cols.saturating_sub(1)) };
            let key_width = visible_length(key);
            let inline = cols >= 52 || key_width + 2 + visible_length(description) <= cols;
            let prefix = if inline {
                let spaces = if cols >= 52 { key_cols.saturating_sub(key_width) } else { 2 };
                format!("{}{key}{}{}", p.bold, p.reset, " ".repeat(spaces))
            } else {
                for range in wrap_ranges(key, cols, cols, true) {
                    content.push(format!("{}{}{}", p.bold, &key[range], p.reset));
                }
                " ".repeat(indent)
            };
            let first_room = cols.saturating_sub(visible_length(&prefix)).max(1);
            let more_room = cols.saturating_sub(indent).max(1);
            for (i, range) in wrap_ranges(description, first_room, more_room, true).into_iter().enumerate() {
                let lead = if i == 0 { prefix.clone() } else { " ".repeat(indent) };
                content.push(clip_line(&format!("{lead}{}", description[range].trim_start()), cols, p.is_styled()));
            }
        }
    }
    let page = page_size(rows);
    *offset = (*offset).min(content.len().saturating_sub(page));
    let mut lines = Vec::with_capacity(rows);
    let title = if cols >= 26 { "Shortcuts · Keyboard guide" } else { "Shortcuts" };
    lines.push(format!("{}{}{}", p.bold, slice_visible(title, cols), p.reset));
    lines.extend(content.iter().skip(*offset).take(page).cloned());
    lines.resize(rows.saturating_sub(1), String::new());
    let end = (*offset + page).min(content.len());
    let position = format!("{}–{end}/{}", *offset + 1, content.len());
    let controls = if page >= content.len() {
        "Esc or ? to close"
    } else if cols >= 49 {
        "↑↓ scroll · PgUp/PgDn page · Esc close"
    } else if cols >= 20 {
        "↑↓ scroll · Esc back"
    } else {
        "↑↓ · Esc"
    };
    let gap = cols.saturating_sub(visible_length(controls) + visible_length(&position));
    let footer = if gap >= 2 && page < content.len() { format!("{controls}{}{position}", " ".repeat(gap)) } else { slice_visible(controls, cols) };
    lines.push(format!("{}{footer}{}", p.dim, p.reset));
    lines
}
