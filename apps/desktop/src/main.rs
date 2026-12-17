#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

mod manager;
use manager::{Manager as Worker, Settings};
use std::sync::Mutex;
use tauri::{
    menu::{Menu, MenuItem},
    tray::TrayIconBuilder,
    AppHandle, Manager, State,
};

type Local = Mutex<Worker>;
#[tauri::command]
fn snapshot(state: State<Local>) -> serde_json::Value {
    state.lock().unwrap().snapshot()
}
#[tauri::command]
fn save(settings: Settings, state: State<Local>) -> Result<(), &'static str> {
    state.lock().unwrap().save(settings)
}
fn refresh(app: &AppHandle) {
    let label = app.state::<Local>().lock().unwrap().label();
    if let Some(tray) = app.tray_by_id("worker") {
        let _ = tray.set_tooltip(Some(label));
    }
    if let Some(w) = app.get_webview_window("main") {
        let _ = w.set_title(label);
    }
}
#[tauri::command]
fn control(
    app: AppHandle,
    action: String,
    consent: bool,
    category: Option<String>,
    kind: Option<String>,
    image_id: Option<String>,
    task: Option<String>,
    code: Option<String>,
) -> Result<(), &'static str> {
    let state = app.state::<Local>();
    let mut worker = state.lock().unwrap();
    match action.as_str() {
        "pause" | "resume" => worker.pause(action == "pause")?,
        "stop" => worker.stop(),
        "cancel-task" => worker.cancel_task(task.as_deref().unwrap_or(""))?,
        "setup-check" | "setup-login" | "setup-unlogin" | "setup-wsl" | "setup-docker"
        | "setup-prepare" | "setup-test" | "setup-discover" | "setup-tailnet" | "setup-pair" | "enroll" | "start"
        | "runtime-inbox" | "runtime-admit" | "runtime-approve" | "runtime-reject"
        | "runtime-revoke" | "runtime-status" | "runtime-prepare" | "runtime-clean" => {
            let child = worker.spawn_request(
                code.as_deref().unwrap_or(""),
                &action,
                consent,
                category.as_deref().unwrap_or(""),
                kind.as_deref().unwrap_or(""),
                image_id.as_deref().unwrap_or(""),
            )?;
            let handle = app.clone();
            std::thread::spawn(move || {
                let state = handle.state::<Local>();
                let success = manager::watch(child, |frame| {
                    let changed = {
                        let mut w = state.lock().unwrap();
                        let label = w.label();
                        w.observe(frame);
                        w.label() != label
                    };
                    if changed {
                        refresh(&handle);
                    }
                });
                let quit = {
                    let mut w = state.lock().unwrap();
                    w.finish(success);
                    w.quitting
                };
                if quit {
                    handle.exit(0);
                } else {
                    refresh(&handle);
                }
            });
        }
        _ => return Err("Unknown action."),
    }
    drop(worker);
    refresh(&app);
    Ok(())
}
fn tray(app: &AppHandle) -> tauri::Result<()> {
    let show = MenuItem::with_id(app, "show", "Show GRID Worker", true, None::<&str>)?;
    let pause = MenuItem::with_id(app, "pause", "Pause participation", true, None::<&str>)?;
    let stop = MenuItem::with_id(app, "stop", "Stop participation", true, None::<&str>)?;
    let quit = MenuItem::with_id(app, "quit", "Quit GRID Worker", true, None::<&str>)?;
    let menu = Menu::with_items(app, &[&show, &pause, &stop, &quit])?;
    TrayIconBuilder::with_id("worker")
        .icon(app.default_window_icon().unwrap().clone())
        .menu(&menu)
        .on_menu_event(|app, event| match event.id.as_ref() {
            "show" => {
                if let Some(w) = app.get_webview_window("main") {
                    let _ = w.show();
                    let _ = w.unminimize();
                    let _ = w.set_focus();
                }
            }
            "quit" => app.exit(0),
            id => {
                if let Err(e) = control(app.clone(), id.into(), false, None, None, None, None, None)
                {
                    let state = app.state::<Local>();
                    let mut w = state.lock().unwrap();
                    if w.running {
                        w.stop();
                        w.observe(serde_json::json!({"msg":"desktop error","reason":e}));
                    }
                }
            }
        })
        .build(app)?;
    Ok(())
}
fn main() {
    tauri::Builder::default()
        .plugin(
            tauri::plugin::Builder::<tauri::Wry>::new("local-only")
                .on_navigation(|_, url| {
                    matches!(
                        (url.scheme(), url.host_str()),
                        ("tauri", Some("localhost")) | ("http" | "https", Some("tauri.localhost"))
                    ) && url.port().is_none()
                })
                .build(),
        )
        .setup(|app| {
            app.manage(Mutex::new(Worker::open(app.path().app_local_data_dir()?)?));
            let _ = tray(app.handle());
            refresh(app.handle());
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![snapshot, save, control])
        .build(tauri::generate_context!())
        .expect("GRID desktop startup failed")
        .run(|app, event| {
            if let tauri::RunEvent::ExitRequested { api, .. } = event {
                let state = app.state::<Local>();
                let mut worker = state.lock().unwrap();
                worker.quitting = true;
                if worker.running {
                    api.prevent_exit();
                    worker.stop();
                }
            }
        });
}
