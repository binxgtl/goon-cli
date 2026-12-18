use serde_json::{json, Value};
use std::path::Path;
use std::process::{Command, Output};
use tempfile::tempdir;

const HERE: &str = "00000000-0000-4000-8000-000000000001";
const OTHER: &str = "00000000-0000-4000-8000-000000000002";

fn goon(root: &Path, cwd: &Path, args: &[&str]) -> Output {
    Command::new(env!("CARGO_BIN_EXE_goon")).env_clear().env("XDG_CONFIG_HOME", root.join("config")).env("XDG_DATA_HOME", root.join("data")).current_dir(cwd).args(args).output().unwrap()
}

fn stdout(output: Output) -> String {
    assert!(output.status.success(), "{}", String::from_utf8_lossy(&output.stderr));
    assert!(output.stderr.is_empty(), "{}", String::from_utf8_lossy(&output.stderr));
    String::from_utf8(output.stdout).unwrap()
}

fn seed_session(root: &Path, workspace: &Path, id: &str, updated_at: &str) {
    let sessions = root.join("data/goon/sessions");
    std::fs::create_dir_all(&sessions).unwrap();
    let cwd = goon::config::realpath(workspace).unwrap();
    let session = json!({
        "version": 1,
        "id": id,
        "cwd": cwd,
        "updatedAt": updated_at,
        "model": "offline-model",
        "title": if id == OTHER { "draft\u{1b}[31m\nreview\u{1b}[0m" } else { "workspace notes" },
        "messages": [],
    });
    std::fs::write(sessions.join(format!("{id}.json")), serde_json::to_vec(&session).unwrap()).unwrap();
}

#[test]
fn sessions_here_filters_both_formats_without_provider_setup() {
    let dir = tempdir().unwrap();
    let root = dir.path();
    let here = root.join("workspace");
    let other = root.join("workspace-neighbor");
    std::fs::create_dir_all(&here).unwrap();
    std::fs::create_dir_all(&other).unwrap();
    seed_session(root, &here, HERE, "2026-12-01T00:00:00.000Z");
    seed_session(root, &other, OTHER, "2026-12-02T00:00:00.000Z");
    let config = root.join("config/goon");
    std::fs::create_dir_all(&config).unwrap();
    std::fs::write(config.join("config.json"), r#"{"baseUrl":"not-a-url"}"#).unwrap();

    let all: Value = serde_json::from_str(&stdout(goon(root, &here, &["sessions", "--json", "-C", "../workspace-neighbor"]))).unwrap();
    let all = all.as_array().unwrap();
    assert_eq!(all.len(), 2);
    assert_eq!(all[0]["id"], OTHER);
    assert_eq!(all[0]["title"], "draft\u{1b}[31m\nreview\u{1b}[0m");
    assert_eq!(all[1]["id"], HERE);

    let scoped: Value = serde_json::from_str(&stdout(goon(root, &here, &["sessions", "--here", "--json"]))).unwrap();
    assert_eq!(scoped, json!([all[1]]));

    let text = stdout(goon(root, &here, &["sessions", "--here", "-C", "../workspace-neighbor"]));
    assert!(text.starts_with(OTHER), "{text}");
    assert!(!text.contains(HERE), "{text}");
    assert_eq!(text.lines().count(), 1);
    assert!(text.contains("[draft review]"), "{text:?}");
    assert!(!text.contains('\u{1b}'), "{text:?}");

    #[cfg(unix)]
    {
        std::os::unix::fs::symlink(&here, root.join("alias")).unwrap();
        let via_alias: Value = serde_json::from_str(&stdout(goon(root, root, &["sessions", "--here", "-C", "alias", "--json"]))).unwrap();
        assert_eq!(via_alias, scoped);
    }
}

#[test]
fn sessions_here_has_an_empty_result_and_rejects_invalid_usage() {
    let dir = tempdir().unwrap();
    let root = dir.path();
    assert_eq!(stdout(goon(root, root, &["sessions", "--here", "--json"])), "[]\n");
    assert_eq!(stdout(goon(root, root, &["sessions", "--here"])), "No saved sessions in this workspace.\n");
    assert!(stdout(goon(root, root, &["sessions", "--help"])).contains("goon sessions [--here]"));

    let missing = goon(root, root, &["sessions", "--here", "-C", "missing"]);
    assert!(!missing.status.success());
    assert!(String::from_utf8_lossy(&missing.stderr).contains("missing"));

    std::fs::write(root.join("file"), "").unwrap();
    let file = goon(root, root, &["sessions", "--here", "-C", "file"]);
    assert!(!file.status.success());
    assert!(String::from_utf8_lossy(&file.stderr).contains("Not a workspace directory"));

    let wrong_command = goon(root, root, &["doctor", "--here"]);
    assert!(!wrong_command.status.success());
    assert!(String::from_utf8_lossy(&wrong_command.stderr).contains("--here is only supported by goon sessions."));
}

#[test]
fn sessions_search_matches_titles_and_ids_and_combines_with_here() {
    let dir = tempdir().unwrap();
    let root = dir.path();
    let here = root.join("workspace");
    let other = root.join("other");
    for path in [&here, &other] {
        std::fs::create_dir_all(path).unwrap();
    }
    let older = "abcdef00-0000-4000-8000-000000000001";
    let newer = "abcdef00-0000-4000-8000-000000000002";
    seed_session(root, &here, older, "2026-12-01T00:00:00.000Z");
    seed_session(root, &other, newer, "2026-12-02T00:00:00.000Z");
    for id in [older, newer] {
        let file = root.join(format!("data/goon/sessions/{id}.json"));
        let mut row: Value = serde_json::from_slice(&std::fs::read(&file).unwrap()).unwrap();
        row["title"] = json!(if id == older { "Ghi chú: Tối ưu CLI" } else { "Kế hoạch Tối ưu app" });
        row["messages"] = json!([{ "role": "user", "content": "private transcript phrase" }]);
        std::fs::write(file, serde_json::to_vec(&row).unwrap()).unwrap();
    }
    let config = root.join("config/goon");
    std::fs::create_dir_all(&config).unwrap();
    std::fs::write(config.join("config.json"), r#"{"baseUrl":"not-a-url"}"#).unwrap();
    let list = |args: &[&str]| -> Value { serde_json::from_str(&stdout(goon(root, &here, args))).unwrap() };
    let all = list(&["sessions", "--json"]);
    assert_eq!(all[0]["id"], newer);
    assert_eq!(all[1]["id"], older);
    assert_eq!(list(&["sessions", "--search", " TO\u{302}\u{301}I ƯU ", "--json"]), all);
    assert_eq!(list(&["sessions", "--search=ABCDEF", "--here", "-C", "../other", "--json"]), json!([all[0]]));
    assert_eq!(list(&["sessions", "--search", "abcdef00-0000-4000-8000-000000000001", "--json"]), json!([all[1]]));
    assert_eq!(list(&["sessions", "--search", "private transcript", "--json"]), json!([]));
    assert_eq!(list(&["sessions", "--search", "offline-model", "--json"]), json!([]));
    assert_eq!(stdout(goon(root, &here, &["sessions", "--search", "app", "--here"])), "No matching sessions in this workspace.\n");
    assert_eq!(stdout(goon(root, &here, &["sessions", "--search", "not a match"])), "No matching sessions.\n");

    for (args, error) in
        [(&["doctor", "--search", "frontend"][..], "--search is only supported by goon sessions."), (&["sessions", "--search", "  "][..], "--search needs a non-empty title or session ID prefix.")]
    {
        let failed = goon(root, &here, args);
        assert!(!failed.status.success());
        assert!(String::from_utf8_lossy(&failed.stderr).contains(error));
    }
}

#[test]
fn sessions_search_can_find_a_real_stub_session_by_id_but_not_by_prompt_text() {
    let dir = tempdir().unwrap();
    let root = dir.path();
    let prompt = "ordinary stub prompt, not a title";
    let run = stdout(goon(root, root, &["--stub", "--no-mcp", "--no-subagents", "--no-verify", "--json", "-p", prompt]));
    let opened: Value = serde_json::from_str(run.lines().next().unwrap()).unwrap();
    let id = opened["id"].as_str().unwrap();
    let prefix = id.get(..8).unwrap();
    let matching: Value = serde_json::from_str(&stdout(goon(root, root, &["sessions", "--here", "--search", prefix, "--json"]))).unwrap();
    assert_eq!(matching.as_array().unwrap().len(), 1);
    assert_eq!(matching[0]["id"], id);
    assert_eq!(matching[0]["preview"], prompt);
    assert_eq!(stdout(goon(root, root, &["sessions", "--search", prompt, "--json"])), "[]\n");
}
