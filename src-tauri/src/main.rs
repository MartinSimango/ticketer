//! The Ticketer desktop app: a window for the daemon's web UI. Closing it
//! leaves the daemon running.

// Without a terminal window next to it.
#![cfg_attr(all(windows, not(debug_assertions)), windows_subsystem = "windows")]

mod cli;
mod flow;
#[cfg(target_os = "macos")]
mod menu;

use std::fs;
use std::net::TcpStream;
use std::path::PathBuf;
use std::sync::Mutex;
use std::thread;
use std::time::{Duration, Instant};

use tauri::webview::NewWindowResponse;
use tauri::{AppHandle, Manager, Url, WebviewUrl, WebviewWindowBuilder};

use cli::Cli;
use flow::{Lost, Navigation, Next, Screen, Versions, View, START};
#[cfg(target_os = "macos")]
use menu::with_menu;

const WINDOW: &str = "main";
/// Opens an address in the user's browser.
#[cfg(target_os = "macos")]
const BROWSER: &[&str] = &["open"];
#[cfg(target_os = "linux")]
const BROWSER: &[&str] = &["xdg-open"];
#[cfg(windows)]
const BROWSER: &[&str] = &["rundll32.exe", "url.dll,FileProtocolHandler"];

struct Shell {
    cli: Cli,
    view: Mutex<View>,
    session: Mutex<Session>,
    /// Remembers the versions the user chose to keep.
    kept_file: PathBuf,
}

/// What the app remembers until it quits.
#[derive(Default)]
struct Session {
    /// The page to return to when a daemon that was lost is back.
    last_page: Option<Url>,
    /// The screen after a start or restart that didn't work out.
    outcome: Option<Screen>,
}

impl Shell {
    fn kept(&self) -> Versions {
        fs::read(&self.kept_file)
            .ok()
            .and_then(|b| serde_json::from_slice(&b).ok())
            .unwrap_or_default()
    }

    /// Without the file the app only asks again.
    fn keep(&self, versions: &Versions) {
        if let (Some(dir), Ok(json)) = (self.kept_file.parent(), serde_json::to_vec(versions)) {
            let _ = fs::create_dir_all(dir);
            let _ = fs::write(&self.kept_file, json);
        }
    }

    /// Follows up on the daemon's status: with a screen, or by leaving for the
    /// daemon's page.
    fn follow(&self, app: &AppHandle, next: Next) -> Screen {
        let url = match next {
            Next::Show(screen) => return screen,
            Next::Connect(url) => url,
        };
        let url = {
            let mut session = self.session.lock().unwrap();
            session.outcome = None;
            flow::landing(url, session.last_page.take().as_ref())
        };
        self.go(app, View::Daemon(url));
        Screen::Connecting
    }

    fn go(&self, app: &AppHandle, view: View) {
        let url = match &view {
            View::Start => Url::parse(START).expect("START is a URL"),
            View::Daemon(url) => url.clone(),
        };
        *self.view.lock().unwrap() = view;
        if let Some(window) = app.get_webview_window(WINDOW) {
            let _ = window.navigate(url);
        }
    }

    fn navigation(&self, to: &Url) -> bool {
        let decision = flow::navigation(&self.view.lock().unwrap(), to);
        self.browse(&decision, to);
        decision == Navigation::Allow
    }

    fn browse(&self, decision: &Navigation, to: &Url) {
        if *decision == Navigation::Browser {
            // The decision is only for http and https, so this is no option. A
            // Url has no spaces or quotes, so it is one argument on Windows too.
            let opened = cli::command(BROWSER[0])
                .args(&BROWSER[1..])
                .arg(to.as_str())
                .spawn();
            if let Ok(mut child) = opened {
                thread::spawn(move || child.wait());
            }
        }
    }

    /// Runs `daemon start` or `daemon restart`.
    fn launch(&self, app: &AppHandle, command: &str) -> Screen {
        self.session.lock().unwrap().outcome = None;
        let screen = match self.cli.daemon(command) {
            Ok(status) => match flow::differing(&status) {
                Some(versions) if command == "restart" => Screen::Outdated {
                    versions,
                    restarted: true,
                    program: self.cli.program.display().to_string(),
                },
                _ => return self.follow(app, flow::next(&status, &self.kept(), false)),
            },
            Err(failure) => failure.into(),
        };
        self.session.lock().unwrap().outcome = Some(screen.clone());
        screen
    }
}

// The start screen's commands. They run outside the main thread, since they
// wait for the bundled ticketer.

/// Looks at the daemon. The start screen calls it again and again, so that it
/// notices a daemon that something else started.
#[tauri::command(async)]
fn check(app: AppHandle, shell: tauri::State<Shell>) -> Screen {
    let (lost, outcome) = {
        let session = shell.session.lock().unwrap();
        (session.last_page.is_some(), session.outcome.clone())
    };
    match shell.cli.daemon("status") {
        Ok(status) => {
            let next = flow::next(&status, &shell.kept(), lost);
            shell.follow(&app, flow::explained(next, outcome))
        }
        Err(failure) => failure.into(),
    }
}

#[tauri::command(async)]
fn start(app: AppHandle, shell: tauri::State<Shell>) -> Screen {
    shell.launch(&app, "start")
}

#[tauri::command(async)]
fn restart(app: AppHandle, shell: tauri::State<Shell>) -> Screen {
    shell.launch(&app, "restart")
}

/// Connects to a daemon of another version, and doesn't ask about it again.
#[tauri::command(async)]
fn keep(app: AppHandle, shell: tauri::State<Shell>, versions: Versions) -> Screen {
    shell.keep(&versions);
    check(app, shell)
}

/// Watches the daemon while its page is open. The page reconnects by itself, so
/// this acts only if the daemon stays away or returns at another address.
fn watch(app: AppHandle) {
    let shell = app.state::<Shell>();
    let mut gone_since = None;
    loop {
        thread::sleep(Duration::from_secs(if gone_since.is_some() {
            1
        } else {
            2
        }));
        let View::Daemon(url) = shell.view.lock().unwrap().clone() else {
            gone_since = None;
            continue;
        };
        if accepts(&url) {
            gone_since = None;
            continue;
        }
        let page = app
            .get_webview_window(WINDOW)
            .and_then(|w| w.url().ok())
            .filter(|page| page.origin() == url.origin())
            .unwrap_or(url);
        let since = *gone_since.get_or_insert_with(Instant::now);
        match flow::lost(&shell.cli.daemon("status"), &page, since.elapsed()) {
            Lost::Wait => {}
            Lost::Stay => gone_since = None,
            Lost::Move(url) => {
                gone_since = None;
                shell.go(&app, View::Daemon(url));
            }
            Lost::Leave => {
                gone_since = None;
                shell.session.lock().unwrap().last_page = Some(page);
                shell.go(&app, View::Start);
            }
        }
    }
}

/// Whether something listens at the daemon's address. Cheap enough to ask
/// every two seconds.
fn accepts(url: &Url) -> bool {
    url.socket_addrs(|| None)
        .ok()
        .and_then(|addrs| addrs.into_iter().next())
        .is_some_and(|addr| TcpStream::connect_timeout(&addr, Duration::from_secs(2)).is_ok())
}

fn main() {
    let app = tauri::Builder::default();
    #[cfg(target_os = "macos")]
    let app = with_menu(app);
    app.invoke_handler(tauri::generate_handler![check, start, restart, keep])
        .setup(|app| {
            app.manage(Shell {
                cli: Cli::bundled()?,
                view: Mutex::new(View::Start),
                session: Mutex::default(),
                kept_file: app.path().app_config_dir()?.join("kept-versions.json"),
            });
            let (inside, new_window) = (app.handle().clone(), app.handle().clone());
            WebviewWindowBuilder::new(app, WINDOW, WebviewUrl::App("index.html".into()))
                .title("Ticketer")
                .inner_size(1200.0, 800.0)
                .min_inner_size(900.0, 600.0)
                .on_navigation(move |to| inside.state::<Shell>().navigation(to))
                .on_new_window(move |to, _| {
                    let shell = new_window.state::<Shell>();
                    let decision = flow::elsewhere(&shell.view.lock().unwrap(), &to);
                    shell.browse(&decision, &to);
                    NewWindowResponse::Deny
                })
                .build()?;
            let app = app.handle().clone();
            thread::spawn(move || watch(app));
            Ok(())
        })
        .run(tauri::generate_context!())
        .expect("error while running Ticketer");
}
