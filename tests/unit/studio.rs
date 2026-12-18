//! Exercise Studio through the real CLI against a loopback provider; no real keys or network.
use crate::common::*;
use std::process::{Output, Stdio};
use tokio::io::AsyncWriteExt;

async fn studio_run(f: &Fixture, base_url: &str, extra: &[&str], key: Option<&str>, prompt: &str) -> Output {
    let mut cmd = tokio::process::Command::new(env!("CARGO_BIN_EXE_goon"));
    cmd.args(["--studio", "--json", "--provider", "openai-compatible", "--model", "test-model", "--timeout-ms", "3000", "--cwd"])
        .arg(&f.cwd)
        .args(extra)
        .current_dir(&f.cwd)
        .env_remove("GOON_API_KEY")
        .env("XDG_CONFIG_HOME", &f.config)
        .env("XDG_DATA_HOME", &f.data)
        .env("GOON_MODEL", "ENV_MODEL_CANARY")
        .env("GOON_STUDIO_BASE_URL", base_url)
        .env("GOON_BASE_URL", "https://unused.invalid/")
        .env("NO_PROXY", "127.0.0.1")
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .kill_on_drop(true);
    if let Some(key) = key {
        cmd.env("GOON_API_KEY", key);
    }
    let mut child = cmd.spawn().unwrap();
    let mut stdin = child.stdin.take().unwrap();
    let _ = stdin.write_all(prompt.as_bytes()).await;
    drop(stdin);
    tokio::time::timeout(std::time::Duration::from_secs(8), child.wait_with_output()).await.unwrap().unwrap()
}

#[tokio::test]
async fn studio_sends_only_explicit_prompt_and_workspace_tool_results() {
    let f = fixture();
    let private_cfg = f.config.join("goon");
    std::fs::create_dir_all(private_cfg.join("skills/example-skill")).unwrap();
    std::fs::write(private_cfg.join("config.json"), json!({ "model": "CONFIG_MODEL_CANARY", "memoryEnabled": true, "eventLog": true }).to_string()).unwrap();
    std::fs::write(private_cfg.join("memories.json"), r#"[{"text":"USER_MEMORY_CANARY"}]"#).unwrap();
    std::fs::write(private_cfg.join("skills/example-skill/SKILL.md"), "# User skill\nUSER_SKILL_CANARY").unwrap();
    std::fs::write(f.root.join("AGENTS.md"), "PARENT_GUIDANCE_CANARY").unwrap();
    f.write("AGENTS.md", "PROJECT_GUIDANCE_CANARY");
    f.write("attached.txt", "AUTO_ATTACHMENT_CANARY");
    f.write("doc.txt", "EXPLICIT_WORKSPACE_READ");
    let saved_sessions = f.data.join("goon/sessions");
    std::fs::create_dir_all(&saved_sessions).unwrap();
    let prior_id = "a3335555-0000-4000-8000-000000000002";
    let prior = saved_sessions.join(format!("{prior_id}.json"));
    let history = json!({
        "version": 1, "id": prior_id, "cwd": f.cwd, "createdAt": "2025-01-01T12:00:00.000Z", "updatedAt": "2025-01-01T12:00:00.000Z",
        "provider": "openai-compatible", "model": "test-model", "baseUrl": "http://localhost/v1",
        "messages": [{"role":"user","content":"CACHED_HISTORY_CANARY"}], "tokens": 0, "compactions": 0
    })
    .to_string();
    std::fs::write(&prior, &history).unwrap();
    let p = provider(|_, nth| {
        if nth == 1 {
            calls(vec![tc("read", "read_file", json!({ "path": "doc.txt" })), tc("search", "search", json!({ "query": "EXPLICIT_WORKSPACE_READ", "path": "." }))])
        } else {
            text("studio answer")
        }
    })
    .await;
    let prompt = "Explain this @attached.txt and $example-skill.";
    let output = studio_run(&f, &p.url, &["--read-only"], Some("loopback-mock"), prompt).await;
    assert!(output.status.success(), "{} {}", String::from_utf8_lossy(&output.stdout), String::from_utf8_lossy(&output.stderr));
    let requests = p.requests();
    assert_eq!(requests.len(), 2);
    assert!(requests[0]["messages"].as_array().unwrap().iter().any(|m| m["role"] == "user" && m["content"] == prompt));
    let tool_names = requests[0]["tools"].as_array().unwrap().iter().map(|t| t["function"]["name"].as_str().unwrap()).collect::<BTreeSet<_>>();
    assert_eq!(tool_names, BTreeSet::from(["list_files", "read_file", "search"]));
    assert!(!requests[0].to_string().contains("EXPLICIT_WORKSPACE_READ"));
    assert!(requests[1].to_string().contains("EXPLICIT_WORKSPACE_READ"));
    assert!(requests[1].to_string().contains("doc.txt:1:EXPLICIT_WORKSPACE_READ"));
    let sent = json!(requests).to_string();
    for omitted in [
        "PARENT_GUIDANCE_CANARY",
        "PROJECT_GUIDANCE_CANARY",
        "USER_MEMORY_CANARY",
        "USER_SKILL_CANARY",
        "AUTO_ATTACHMENT_CANARY",
        "CACHED_HISTORY_CANARY",
        "CONFIG_MODEL_CANARY",
        "ENV_MODEL_CANARY",
        "credentials.json",
        "sessions and logs",
    ] {
        assert!(!sent.contains(omitted), "model request contained {omitted}");
    }
    assert!(!sent.contains(f.cwd.to_string_lossy().replace('\\', "\\\\").as_str()));
    assert!(p.header(0, "x-session-id").is_none());
    assert!(p.header(0, "x-opencode-session").is_none());
    assert_eq!(std::fs::read_to_string(&prior).unwrap(), history);
    assert_eq!(std::fs::read_dir(&saved_sessions).unwrap().count(), 1);
}

#[tokio::test]
async fn studio_fails_closed_without_read_only_with_resume_or_without_an_explicit_key() {
    let f = fixture();
    let private_cfg = f.config.join("goon");
    std::fs::create_dir_all(&private_cfg).unwrap();
    std::fs::write(private_cfg.join("credentials.json"), r#"{"GOON_API_KEY":"SAVED_KEY_CANARY"}"#).unwrap();
    let p = provider(|_, _| text("should not be called")).await;
    let cases: &[(&[&str], Option<&str>, &str)] = &[
        (&[], Some("loopback-mock"), "requires --read-only"),
        (&["--read-only", "--yolo"], Some("loopback-mock"), "does not support --yolo"),
        (&["--read-only", "--resume", "latest"], Some("loopback-mock"), "does not support --resume"),
        (&["--read-only", "doctor"], Some("loopback-mock"), "not subcommands"),
        (&["--read-only"], None, "Missing GOON_API_KEY"),
    ];
    for (args, key, message) in cases.iter().copied() {
        let output = studio_run(&f, &p.url, args, key, "a benign prompt").await;
        assert!(!output.status.success());
        let shown = String::from_utf8_lossy(&output.stdout);
        assert!(shown.contains(message), "expected {message}, got {shown}");
        assert!(!shown.contains("SAVED_KEY_CANARY"));
    }
    assert_eq!(p.count(), 0);
    assert!(!f.data.exists());
}
