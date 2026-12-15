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
    minimum: u8,
    drain: u8,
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
            minimum: 0,
            drain: 0,
        }
    }
}
impl Settings {
    fn validate(&self) -> Result<()> {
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
    pub fn spawn(&mut self, action: &str, consent: bool) -> Result<Child> {
        if self.running || self.quitting {
            return Err("Wait for the worker to stop.");
        }
        self.profile.settings.validate()?;
        match action {
            "enroll" => (),
            "start"
                if consent
                    && !self.profile.pin.is_empty()
                    && !self.profile.settings.image.is_empty() =>
            {
                ()
            }
            _ => return Err("Enroll, pin an image and confirm participation first."),
        }
        self.set_pause(false)?;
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
        let request = json!({"action":action,"consent":consent,"settings":self.profile.settings,"pin":self.profile.pin});
        if writeln!(pipe, "{request}").is_err() {
            drop(pipe);
            let _ = child.wait();
            return Err("The worker closed its control pipe.");
        }
        self.pipe = Some(pipe);
        self.running = true;
        self.mode = action.into();
        self.connection = "starting".into();
        self.error.clear();
        Ok(child)
    }
    pub fn stop(&mut self) {
        self.pipe.take();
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
        } else if self.mode == "enroll" {
            "GRID • Enrolling"
        } else {
            "GRID • Participation enabled"
        }
    }
    pub fn finish(&mut self, success: bool) {
        if !success && self.pipe.is_some() && self.error.is_empty() {
            self.error =
                "Worker exited. Check the controller, certificates and enrollment approval.".into();
        }
        self.stop();
        self.running = false;
        self.mode.clear();
        self.connection = "stopped".into();
        self.paused = false;
        self.power.clear();
        self.battery = Value::Null;
        self.charging = Value::Null;
        self.task = Value::Null;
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
            "enrolled" if self.mode == "enroll" => {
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
                self.battery = v["battery"].clone();
                self.charging = v["charging"].clone();
                self.power = field("power")
                    .trim_start_matches("POWER_PARTICIPATION_")
                    .into();
                return;
            }
            "execution started" => {
                self.task = json!({"id":field("task_id"),"operation":field("operation"),"started":field("time")});
                detail = field("operation").into();
            }
            "execution ended" => self.task = Value::Null,
            "container log" if !self.task.is_null() => detail = field("event").into(),
            "execution reported" => {
                detail = if v["success"] == true {
                    "success"
                } else {
                    "failed"
                }
                .into()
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
            | "execution cancelled"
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
