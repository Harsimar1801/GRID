use super::*;
fn profile(test: &str) -> Manager {
    let dir = std::env::temp_dir().join(format!(
        "grid-desktop-{}-{}-{}",
        test,
        std::process::id(),
        std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .unwrap()
            .as_nanos()
    ));
    Manager::open(dir).unwrap()
}

#[test]
fn profile_restart_is_off_and_controller_change_clears_enrollment() {
    let mut w = profile("restart");
    let dir = w.dir.clone();
    assert!(Manager::open(dir.clone()).is_err());
    w.mode = "enroll".into();
    w.observe(json!({"msg":"enrolled","worker_id":"test-worker","fingerprint":"test-pin"}));
    w.finish(true);
    let limits = Settings {
        ram: 1024,
        tasks: 2,
        image: format!("sha256:{}", "a".repeat(64)),
        ..Settings::default()
    };
    w.save(limits).unwrap();
    drop(w);
    let mut w = Manager::open(dir.clone()).unwrap();
    assert_eq!(w.snapshot()["worker"], "test-worker");
    assert_eq!(w.snapshot()["settings"]["ram"], 1024);
    assert!(!w.running && w.pipe.is_none());
    assert!(w.spawn("start", false, "", "", "").is_err());
    assert!(w.spawn("shell", true, "", "", "").is_err());
    assert!(w
        .save(Settings {
            drain: 10,
            minimum: 20,
            ..Settings::default()
        })
        .is_err());
    assert!(w
        .save(Settings {
            address: "http://example:123".into(),
            ..Settings::default()
        })
        .is_err());
    w.save(Settings {
        address: "localhost:55051".into(),
        ..Settings::default()
    })
    .unwrap();
    assert!(w.profile.pin.is_empty());
    assert!(w.spawn("start", true, "", "", "").is_err());
    drop(w);
    fs::remove_dir_all(dir).unwrap();
}
#[test]
fn pause_and_event_projection() {
    let mut w = profile("events");
    let dir = w.dir.clone();
    w.set_pause(true).unwrap();
    assert!(dir.join("paused").exists());
    w.set_pause(false).unwrap();
    assert!(!dir.join("paused").exists());
    w.observe(json!({"msg":"worker telemetry accepted","power":"POWER_PARTICIPATION_READY","charging":false,"battery":0}));
    assert_eq!(w.snapshot()["battery"], 0);
    w.observe(json!({"msg":"execution started","operation":"text.lines","task_id":"one","lease_id":"private-placeholder"}));
    assert_eq!(w.snapshot()["task"]["operation"], "text.lines");
    assert!(w.label().contains("Executing remote work"));
    for n in 0..180 {
        w.observe(json!({"msg":"checkpoint published","completed_batches":n,"session_id":"private-placeholder"}));
    }
    w.observe(json!({"msg":"unknown","raw":"private-placeholder"}));
    assert_eq!(w.logs.len(), 150);
    assert!(!w.snapshot().to_string().contains("private-placeholder"));
    w.finish(false);
    assert!(w.snapshot()["task"].is_null());
    drop(w);
    fs::remove_dir_all(dir).unwrap();
}

#[test]
fn local_runtime_actions_and_history() {
    let mut worker = profile("runtime");
    let dir = worker.dir.clone();
    assert!(worker
        .spawn("runtime-clean", false, "", "python", "")
        .is_err());
    assert!(worker.spawn("start", true, "gpu", "", "").is_err());
    assert!(worker.cancel_task("wrong").is_err());
    worker.mode = "runtime-status".into();
    worker.observe(json!({"msg":"desktop runtime inventory","inventory":{"used_bytes":123}}));
    assert_eq!(worker.snapshot()["inventory"]["used_bytes"], 123);
    worker.finish(true);
    worker.observe(json!({"msg":"execution started","task_id":"one","attempt_id":"a","operation":"grid.python.v1","time":"2026-12-16T04:00:00Z"}));
    worker.observe(
        json!({"msg":"execution usage","task_id":"one","attempt_id":"wrong","memory_bytes":200}),
    );
    assert!(worker.snapshot()["task"]["usage"].is_null());
    worker.observe(json!({"msg":"execution usage","task_id":"one","attempt_id":"a","stage":"run","memory_bytes":100}));
    assert_eq!(worker.snapshot()["task"]["usage"]["memory_bytes"], 100);
    worker.observe(json!({"msg":"execution reported","success":true}));
    worker.observe(json!({"msg":"execution ended"}));
    drop(worker);
    let mut reopened = Manager::open(dir.clone()).unwrap();
    assert_eq!(reopened.snapshot()["history"][0]["outcome"], "success");
    assert_eq!(reopened.snapshot()["category"], "");
    assert_eq!(reopened.snapshot()["mode"], "");
    drop(reopened);
    fs::remove_dir_all(dir).unwrap();
}

#[test]
fn wizard_requires_consent_and_never_persists_code() {
    let mut w = profile("wizard");
    let dir = w.dir.clone();
    let code = "B".repeat(26);
    for action in [
        "setup-pair",
        "setup-prepare",
        "setup-login",
        "setup-wsl",
        "setup-docker",
    ] {
        assert!(w
            .spawn_request(
                if action == "setup-pair" { &code } else { "" },
                action,
                false,
                "",
                "",
                ""
            )
            .is_err());
    }
    w.mode = "setup-pair".into();
    w.observe(json!({"msg":"enrolled","fingerprint":"pin","worker_id":"device","code":code}));
    w.finish(true);
    assert!(!w.snapshot().to_string().contains(&code));
    assert!(!fs::read_to_string(dir.join("profile.json"))
        .unwrap()
        .contains(&code));
    assert_eq!(w.snapshot()["worker"], "device");
    drop(w);
    fs::remove_dir_all(dir).unwrap();
}

#[test]
fn decisions_require_local_consent_and_the_displayed_request() {
    let mut w = profile("request");
    let dir = w.dir.clone();
    w.profile.worker = "owner".into();
    w.mode = "runtime-inbox".into();
    w.observe(json!({"msg":"review inbox","requests":[{"id":"one","worker":"owner","digest":"exact","category":"java","status":"pending"}],"inventory":{"profiles":[]},"secret":"ignored"}));
    w.finish(true);
    assert!(!w.snapshot().to_string().contains("ignored"));
    assert!(w
        .spawn("runtime-approve", false, "", "one", "exact")
        .is_err());
    assert!(w
        .spawn("runtime-approve", true, "", "one", "different")
        .is_err());
    assert!(w.spawn("runtime-revoke", true, "", "one", "exact").is_err());
    assert!(w.spawn("start", true, "java", "one", "exact").is_err());
    assert_eq!(w.snapshot()["mode"], "");
    w.mode = "start".into();
    w.observe(json!({"msg":"review download","bytes":10,"total":45}));
    assert_eq!(w.snapshot()["download"]["bytes"], 10);
    w.finish(true);
    assert!(w.snapshot()["download"].is_null());
    drop(w);
    fs::remove_dir_all(dir).unwrap();
}
