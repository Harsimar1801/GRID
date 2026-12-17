use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use std::{
    collections::VecDeque,
    fs::{self, File},
    io::{BufRead, BufReader, Write},
    path::PathBuf,
    process::{Child, ChildStdin, Command, Stdio},
    time::{Duration, Instant},
};
use sysinfo::System;

#[cfg(test)]
#[path = "tests.rs"]
mod tests;

type Result<T> = std::result::Result<T, &'static str>;
#[derive(Clone, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
pub struct Settings {
    address: String,
    image: String,
    cpu: u16,
    ram: u16,
    tasks: u16,
    charging: bool,
    #[serde(default)]
    share_gpu: bool,
    minimum: u8,
    drain: u8,
    #[serde(default)]
    runtime_cache_mib: u32,
}
impl Default for Settings {
    fn default() -> Self {
        Self {
            address: "127.0.0.1:55051".into(),
            image: String::new(),
            cpu: 1,
            ram: 512,
            tasks: 1,
            charging: false,
            share_gpu: false,
            minimum: 0,
            drain: 0,
            runtime_cache_mib: 0,
        }
    }
}
impl Settings {
    fn validate(&self) -> Result<()> {
        if self.runtime_cache_mib > 65536 {
            return Err("Set the runtime storage limit between 0 and 65536 MiB.");
        }
        let (host, port) = self
            .address
            .rsplit_once(':')
            .ok_or("Enter a controller host and port.")?;
        if self.address.len() > 260
            || host.is_empty()
            || !host
                .bytes()
                .all(|c| c.is_ascii_alphanumeric() || b".-:[]".contains(&c))
            || port.parse::<u16>().unwrap_or(0) == 0
        {
            return Err("Check the controller host and port.");
        }
        if !self.image.is_empty()
            && !(self.image.len() == 71
                && self.image.starts_with("sha256:")
                && self.image[7..]
                    .bytes()
                    .all(|c| c.is_ascii_digit() || matches!(c, b'a'..=b'f')))
        {
            return Err("Paste the full sha256 image ID from Docker.");
        }
        if !(1..=1024).contains(&self.cpu)
            || !(64..=4096).contains(&self.ram)
            || !(1..=1024).contains(&self.tasks)
        {
            return Err("Check CPU, RAM and task limits.");
        }
        if self.drain > 100 || self.minimum > 100 || (self.drain != 0 && self.drain < self.minimum)
        {
            return Err(
                "Set the drain threshold at or above the minimum, or use zero to disable it.",
            );
        }
        Ok(())
    }
}
#[derive(Default, Deserialize, Serialize)]
struct Profile {
    settings: Settings,
    worker: String,
    pin: String,
}

pub struct Manager {
    dir: PathBuf,
    _lock: File,
    profile: Profile,
    pipe: Option<ChildStdin>,
    pub running: bool,
    mode: String,
    connection: String,
    paused: bool,
    power: String,
    battery: Value,
    charging: Value,
    task: Value,
    setup: Value,
    inventory: Value,
    inbox: Value,
    download: Value,
    gpus: Value,
    category: String,
    history: VecDeque<Value>,
    logs: VecDeque<Value>,
    error: String,
    system: System,
    last: Instant,
    cpu: Option<f32>,
    pub quitting: bool,
}
impl Manager {
    pub fn open(dir: PathBuf) -> std::io::Result<Self> {
        fs::create_dir_all(&dir)?;
        let lock = File::create(dir.join("desktop.lock"))?;
        lock.try_lock()
            .map_err(|_| std::io::Error::other("GRID Worker is already open"))?;
        let path = dir.join("profile.json");
        let profile = if path.exists() {
            serde_json::from_slice(&fs::read(path)?)?
        } else {
            Profile::default()
        };
        let mut system = System::new();
        system.refresh_cpu_all();
        system.refresh_memory();
        let history = fs::read(dir.join("execution-history.json"))
            .ok()
            .filter(|raw| raw.len() <= 65536)
            .and_then(|raw| serde_json::from_slice::<VecDeque<Value>>(&raw).ok())
            .unwrap_or_default()
            .into_iter()
            .take(50)
            .collect();
        Ok(Self {
            dir,
            _lock: lock,
            profile,
            pipe: None,
            running: false,
            mode: String::new(),
            connection: "stopped".into(),
            paused: false,
            power: String::new(),
            battery: Value::Null,
            charging: Value::Null,
            task: Value::Null,
            setup: json!({}),
            inventory: Value::Null,
            inbox: Value::Null,
            download: Value::Null,
            gpus: Value::Null,
            category: String::new(),
            history,
            logs: VecDeque::new(),
            error: String::new(),
            system,
            last: Instant::now(),
            cpu: None,
            quitting: false,
        })
    }
    fn persist(&self, p: &Profile) -> Result<()> {
        let tmp = self.dir.join("profile.tmp");
        fs::write(&tmp, serde_json::to_vec(p).unwrap())
            .and_then(|_| fs::rename(tmp, self.dir.join("profile.json")))
            .map_err(|_| "Could not save the local profile.")
    }
    pub fn save(&mut self, settings: Settings) -> Result<()> {
        if self.running {
            return Err("Stop the worker before changing its settings.");
        }
        settings.validate()?;
        let mut next = Profile {
            settings,
            ..Default::default()
        };
        if next.settings.address == self.profile.settings.address {
            next.worker = self.profile.worker.clone();
            next.pin = self.profile.pin.clone();
        }
        self.persist(&next)?;
        self.profile = next;
        self.inbox = Value::Null;
        self.inventory = Value::Null;
        self.error.clear();
        Ok(())
    }
    pub fn snapshot(&mut self) -> Value {
        if self.last.elapsed() >= Duration::from_millis(950) {
            self.system.refresh_cpu_usage();
            self.system.refresh_memory();
            self.cpu = Some(self.system.global_cpu_usage());
            self.last = Instant::now();
        }
        json!({
                   "settings": self.profile.settings,
        "windows":cfg!(windows),"setup":self.setup,"has_bundle":self.dir.join("bundle").exists(),
                   "worker": self.profile.worker,
                   "bundle": self.dir.join("bundle"),
                   "mode": self.mode,
                   "connection": self.connection,
                   "stopping": self.running && self.pipe.is_none(),
                   "paused": self.paused,
                   "power": self.power,
                   "battery": self.battery,
                   "charging": self.charging,
                   "task": self.task,
                   "inventory": self.inventory, "inbox": self.inbox, "download": self.download,
                   "runtime_dir": self.dir.join("runtimes"),
                   "category": self.category,
                   "gpus": self.gpus,
                   "history": self.history,
                   "logs": self.logs,
                   "error": self.error,
                   "hardware": {
                       "cpu": self.cpu,
                       "cores": self.system.cpus().len(),
                       "model": self.system.cpus().first().map(|x|x.brand()),
                       "used": self.system.used_memory(),
                       "total": self.system.total_memory()
                   }
               })
    }
    #[cfg(test)]
    pub fn spawn(
        &mut self,
        action: &str,
        consent: bool,
        category: &str,
        kind: &str,
        image_id: &str,
    ) -> Result<Child> {
        self.spawn_request("", action, consent, category, kind, image_id)
    }
    pub fn spawn_request(
        &mut self,
        code: &str,
        action: &str,
        consent: bool,
        category: &str,
        kind: &str,
        image_id: &str,
    ) -> Result<Child> {
        if self.running || self.quitting {
            return Err("Wait for the worker to stop.");
        }
        self.profile.settings.validate()?;
        if !category.is_empty()
            && (action != "start"
                || !matches!(
                    category,
                    "python" | "native" | "java" | "build" | "video" | "scientific"
                ))
        {
            return Err("Select a supported workload category.");
        }
        let runtime = action.starts_with("runtime-");
        let review = self.inbox["requests"].as_array().and_then(|items| {
            items.iter().find(|r| {
                r["id"] == kind && r["digest"] == image_id && r["worker"] == self.profile.worker
            })
        });
        let decision = review.is_some_and(|r| match action {
            "runtime-approve" | "runtime-reject" => r["status"] == "pending",
            "runtime-revoke" => r["status"] == "approved",
            "start" => r["status"] == "approved" && r["category"] == category,
            _ => false,
        });
        let setup = action.starts_with("setup-");
        if code.len() > 26 || (!code.is_empty() && action != "setup-pair") {
            return Err("Check your invitation code.");
        }
        match action {
            "setup-pair"
                if consent
                    && code.len() == 26
                    && code.bytes().all(|c| c.is_ascii_alphanumeric())
                    && self.profile.worker.is_empty() =>
            {
                ()
            }
            "setup-check" | "setup-login" | "setup-unlogin" | "setup-wsl" | "setup-docker"
            | "setup-prepare" | "setup-test" | "setup-discover" | "setup-tailnet"
                if consent =>
            {
                ()
            }
            "enroll" | "runtime-status" => (),
            "runtime-inbox" if !self.profile.pin.is_empty() => (),
            "runtime-approve" | "runtime-reject" | "runtime-revoke" if consent && decision => (),
            "runtime-prepare" | "runtime-clean" | "runtime-admit"
                if consent
                    && matches!(
                        kind,
                        "python"
                            | "gcc"
                            | "clang"
                            | "java"
                            | "ffmpeg"
                            | "scientific"
                            | "cmake"
                            | "maven"
                            | "gradle"
                            | "go"
                            | "node"
                    )
                    && (action == "runtime-clean"
                        || (image_id.len() == 71
                            && image_id.starts_with("sha256:")
                            && image_id[7..]
                                .bytes()
                                .all(|c| c.is_ascii_digit() || matches!(c, b'a'..=b'f')))) =>
            {
                ()
            }
            "start"
                if consent
                    && (kind.is_empty() || decision)
                    && !self.profile.pin.is_empty()
                    && !self.profile.settings.image.is_empty() =>
            {
                ()
            }
            _ => return Err("Enroll, pin an image and confirm participation first."),
        }
        if !runtime && !setup {
            self.set_pause(false)?;
        }
        let binary = std::env::current_exe()
            .map_err(|_| "Cannot locate GRID Worker.")?
            .with_file_name(format!("grid-worker{}", std::env::consts::EXE_SUFFIX));
        let mut command = Command::new(binary);
        #[cfg(windows)]
        {
            use std::os::windows::process::CommandExt;
            command.creation_flags(0x08000000);
        }
        command
            .arg("--desktop")
            .current_dir(&self.dir)
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::null())
            .env_clear();
        for key in [
            "PATH",
            "SystemRoot",
            "WINDIR",
            "TEMP",
            "TMP",
            "TMPDIR",
            "HOME",
            "USERPROFILE",
            "PATHEXT",
            "LOCALAPPDATA",
            "ProgramFiles",
            "APPDATA",
        ] {
            if let Some(val) = std::env::var_os(key) {
                command.env(key, val);
            }
        }
        let mut child = command
            .spawn()
            .map_err(|_| "Cannot start the bundled GRID agent. Reinstall the application.")?;
        let mut pipe = child.stdin.take().unwrap();
        let request = json!({"action":action,"code":code,"consent":consent,"settings":self.profile.settings,"pin":self.profile.pin,
            "category":category,"kind":kind,"imageId":image_id});
        if writeln!(pipe, "{request}").is_err() {
            drop(pipe);
            let _ = child.wait();
            return Err("The worker closed its control pipe.");
        }
        self.download = Value::Null;
        self.pipe = Some(pipe);
        self.running = true;
        self.mode = action.into();
        if setup {
            self.setup["result"] = Value::Null;
        }
        if action == "setup-tailnet" {
            self.setup["tailnet"] = Value::Null;
        }
        self.category = category.into();
        if runtime {
            self.inbox = Value::Null;
            self.inventory = Value::Null;
        }
        self.connection = "starting".into();
        self.error.clear();
        Ok(child)
    }
    pub fn stop(&mut self) {
        self.pipe.take();
    }
    pub fn cancel_task(&mut self, task: &str) -> Result<()> {
        if self.mode != "start" || task.is_empty() || self.task["id"] != task || self.pipe.is_none()
        {
            return Err("That task is no longer active.");
        }
        self.stop();
        Ok(())
    }
    fn set_pause(&mut self, paused: bool) -> Result<()> {
        let path = self.dir.join("paused");
        let r = if paused {
            File::create(path).map(|_| ())
        } else {
            fs::remove_file(path).or_else(|e| {
                if e.kind() == std::io::ErrorKind::NotFound {
                    Ok(())
                } else {
                    Err(e)
                }
            })
        };
        r.map_err(|_| {
            "Could not update the pause file. Stop the worker and check profile permissions."
        })?;
        self.paused = paused;
        Ok(())
    }
    pub fn pause(&mut self, paused: bool) -> Result<()> {
        if self.mode != "start" || self.pipe.is_none() {
            return Err("No active worker.");
        }
        self.set_pause(paused)
    }
    pub fn label(&self) -> &'static str {
        if !self.task.is_null() {
            "GRID • Executing remote work"
        } else if !self.running {
            "GRID • Participation off"
        } else if self.paused {
            "GRID • Paused"
        } else if self.mode.starts_with("setup-") {
            "GRID • Setup · participation off"
        } else if self.mode == "enroll" {
            "GRID • Enrolling"
        } else if self.mode.starts_with("runtime-") {
            "GRID • Managing runtime cache"
        } else {
            "GRID • Participation enabled"
        }
    }
    pub fn finish(&mut self, success: bool) {
        if !success && self.pipe.is_some() && self.error.is_empty() {
            self.error =
                "Worker exited. Check the controller, certificates and enrollment approval.".into();
        }
        if success && matches!(self.mode.as_str(), "setup-login" | "setup-unlogin") {
            self.setup["login"] = json!(self.mode == "setup-login");
        }
        self.record_task("Worker exited");
        self.stop();
        self.running = false;
        self.mode.clear();
        self.category.clear();
        self.connection = "stopped".into();
        self.paused = false;
        self.power.clear();
        self.battery = Value::Null;
        self.charging = Value::Null;
        self.task = Value::Null;
        self.download = Value::Null;
    }
    fn record_task(&mut self, fallback: &str) {
        if self.task.is_null() {
            return;
        }
        let task = std::mem::take(&mut self.task);
        self.history.truncate(49);
        self.history.push_front(json!({
            "id": task["id"], "operation": task["operation"], "started": task["started"],
            "outcome": task["outcome"].as_str().unwrap_or(fallback)
        }));
        let temp = self.dir.join("execution-history.tmp");
        if fs::write(&temp, serde_json::to_vec(&self.history).unwrap())
            .and_then(|_| fs::rename(&temp, self.dir.join("execution-history.json")))
            .is_err()
        {
            self.error = "Could not save local execution history.".into();
        }
    }
    // Explicit projection only. Never expose raw agent or container output in the webview.
    pub fn observe(&mut self, v: Value) {
        let field = |key: &str| v[key].as_str().unwrap_or("");
        let msg = field("msg");
        let mut detail = String::new();
        match msg {
            "worker lifecycle" => {
                self.connection = field("state").into();
                if self.connection != "registered" {
                    self.battery = Value::Null;
                    self.charging = Value::Null;
                    self.power.clear();
                }
                detail = self.connection.clone()
            }
            "setup checks" if self.mode == "setup-check" => {
                self.setup = json!({"docker":v["docker"],"wsl":v["wsl"],"login":v["login"]});
                self.gpus = v["gpus"]["devices"].clone();
                return;
            }
            "setup discovered" if self.mode == "setup-discover" => {
                self.setup["result"] = json!(field("address"));
                return;
            }
            "setup reachable" if self.mode == "setup-test" => {
                self.setup["result"] = json!("Port reachable. Pair to verify the certificate.");
                return;
            }
            "setup tailnet" if self.mode == "setup-tailnet" => {
                self.setup["tailnet"] = json!(field("address"));
                return;
            }
            "setup invitation reachable" if self.mode == "setup-test" => {
                self.setup["result"] = json!("Controller and invitation ports reachable. Pair to verify the certificate.");
                return;
            }
            "setup invitation unavailable" if self.mode == "setup-test" => {
                self.setup["result"] = json!("Controller reachable. Invitation port unavailable. Ask the operator to open an invitation and check tailnet access.");
                return;
            }
            "setup verified" if self.mode == "setup-test" => {
                self.setup["result"] = json!("Controller TLS verified.");
                return;
            }
            "setup prepared" if self.mode == "setup-prepare" => {
                let mut settings = self.profile.settings.clone();
                settings.image = field("image").into();
                if settings.image.is_empty() || settings.validate().is_err() {
                    self.error = "Invalid bundled image.".into();
                    return;
                }
                let next = Profile {
                    settings,
                    worker: self.profile.worker.clone(),
                    pin: self.profile.pin.clone(),
                };
                match self.persist(&next) {
                    Ok(()) => self.profile = next,
                    Err(e) => self.error = e.into(),
                }
                return;
            }
            "enrolled" if self.mode == "enroll" || self.mode == "setup-pair" => {
                let next = Profile {
                    settings: self.profile.settings.clone(),
                    worker: field("worker_id").into(),
                    pin: field("fingerprint").into(),
                };
                match self.persist(&next) {
                    Ok(()) => self.profile = next,
                    Err(e) => self.error = e.into(),
                }
            }
            "worker telemetry accepted" => {
                self.gpus = if let Some(gpus) = v["gpus"].as_object() {
                    json!(gpus
                        .get("devices")
                        .and_then(Value::as_array)
                        .into_iter()
                        .flatten()
                        .take(32)
                        .map(|gpu| json!({"model":gpu["model"],"vendor_id":gpu["vendor_id"]}))
                        .collect::<Vec<_>>())
                } else {
                    Value::Null
                };
                self.battery = v["battery"].clone();
                self.charging = v["charging"].clone();
                self.power = field("power")
                    .trim_start_matches("POWER_PARTICIPATION_")
                    .into();
                return;
            }
            "execution started" => {
                self.task = json!({"id":field("task_id"),"attempt":field("attempt_id"),"operation":field("operation"),"started":field("time")});
                detail = field("operation").into();
            }
            "execution ended" => self.record_task("Ended without a reported outcome"),
            "execution usage" => {
                if !self.task.is_null()
                    && self.task["id"] == field("task_id")
                    && self.task["attempt"] == field("attempt_id")
                {
                    self.task["usage"] = json!({"stage":field("stage"),
                        "memory_bytes":v["memory_bytes"].as_u64(),"cpu_usec":v["cpu_usec"].as_u64()});
                }
                return;
            }
            "review inbox" if self.mode.starts_with("runtime-") => {
                self.inbox = json!({"requests":v["requests"],"arch":field("arch")});
                self.inventory = v["inventory"].clone();
                return;
            }
            "review download" if self.mode == "start" => {
                self.download = json!({"bytes":v["bytes"].as_u64(),"total":v["total"].as_u64()});
                return;
            }
            "desktop runtime inventory" if self.mode.starts_with("runtime-") => {
                self.inventory = v["inventory"].clone();
                return;
            }
            "container log" if !self.task.is_null() => detail = field("event").into(),
            "execution reported" => {
                detail = if v["success"] == true {
                    "success"
                } else {
                    "failed"
                }
                .into();
                if !self.task.is_null() {
                    self.task["outcome"] = json!(detail);
                }
            }
            "execution cancelled" => {
                if !self.task.is_null() {
                    self.task["outcome"] = json!("Cancelled locally");
                }
                detail = field("code").into();
            }
            "partition resumed" | "checkpoint published" => {
                detail = format!("{} batches", v["completed_batches"])
            }
            "worker power participation changed" => {
                detail = field("power_participation")
                    .trim_start_matches("POWER_PARTICIPATION_")
                    .into()
            }
            "desktop error" => self.error = field("reason").into(),
            "worker authorization or session rejected" => {
                self.error =
                    "Controller rejected this worker. Check approval, expiry and revocation.".into()
            }
            "execution disabled" => {
                self.error =
                    "Isolation or cleanup failed. Inspect local GRID containers before restarting."
                        .into()
            }
            "worker departure unconfirmed"
            | "execution failed"
            | "Docker execution failed"
            | "isolated execution enabled" => detail = field("code").into(),
            _ => return,
        }
        if self.logs.len() == 150 {
            self.logs.pop_back();
        }
        self.logs.push_front(
            json!({"time":field("time"),"message":msg,"detail":detail,"task":field("task_id")}),
        );
    }
}

pub fn watch(mut child: Child, mut update: impl FnMut(Value)) -> bool {
    let reader = BufReader::new(child.stdout.take().unwrap());
    for line in reader.lines().map_while(std::result::Result::ok) {
        if let Ok(frame) = serde_json::from_str(&line) {
            update(frame)
        }
    }
    child.wait().is_ok_and(|status| status.success())
}
