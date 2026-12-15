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
    assert!(w.spawn("start", false).is_err());
    assert!(w.spawn("shell", true).is_err());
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
    assert!(w.spawn("start", true).is_err());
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
