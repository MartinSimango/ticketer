//! What the app decides, apart from how it does it.

use std::time::Duration;

use serde::{Deserialize, Serialize};
use tauri::Url;

use crate::cli::{Failure, State, Status};

/// How long the page of a daemon that is gone stays. The page reconnects by
/// itself and keeps what the user is typing, which leaving it would lose. So
/// this is longer than launchd takes to restart a daemon that crashed, 10
/// seconds.
pub const GRACE: Duration = Duration::from_secs(20);

/// What the start screen shows; start/start.js has the words.
#[derive(Clone, Debug, PartialEq, Serialize)]
#[serde(tag = "name", rename_all = "snake_case")]
pub enum Screen {
    /// The window is leaving for the daemon's page.
    Connecting,
    Stopped {
        /// It ran when the app last looked.
        lost: bool,
    },
    /// It runs but doesn't answer, for example because it is still starting.
    NotAnswering { log_path: String },
    /// The app would start a daemon from somewhere that goes away.
    Misplaced,
    Outdated {
        versions: Versions,
        /// A restart didn't help: another copy of ticketer starts it.
        restarted: bool,
        program: String,
    },
    Failed {
        /// Usually with the path of the log.
        reason: String,
    },
}

impl From<Failure> for Screen {
    fn from(f: Failure) -> Self {
        Screen::Failed { reason: f.message }
    }
}

#[derive(Clone, Debug, Default, Deserialize, PartialEq, Serialize)]
pub struct Versions {
    pub running: String,
    pub bundled: String,
}

#[derive(Debug, PartialEq)]
pub enum Next {
    Connect(Url),
    Show(Screen),
}

/// What to do about the daemon's status, from the start screen. `kept` are the
/// versions for which the user chose not to restart.
pub fn next(status: &Status, kept: &Versions, lost: bool) -> Next {
    let show = match status.state {
        State::Running => match daemon_url(status) {
            Ok(url) => match differing(status) {
                Some(versions) if versions != *kept && !status.temporary => Screen::Outdated {
                    versions,
                    restarted: false,
                    program: String::new(),
                },
                _ => return Next::Connect(url),
            },
            Err(failed) => failed,
        },
        State::NotAnswering => Screen::NotAnswering {
            log_path: status.log_path.clone(),
        },
        State::Stopped if status.temporary => Screen::Misplaced,
        State::Stopped => Screen::Stopped { lost },
    };
    Next::Show(show)
}

/// `next`, but still with the outcome of the last start or restart if that
/// explains the same thing better.
pub fn explained(next: Next, outcome: Option<Screen>) -> Next {
    match (&next, outcome) {
        (Next::Show(Screen::Stopped { .. }), Some(outcome @ Screen::Failed { .. })) => {
            Next::Show(outcome)
        }
        (
            Next::Show(Screen::Outdated { versions, .. }),
            Some(Screen::Outdated {
                versions: after,
                restarted,
                program,
            }),
        ) if *versions == after => Next::Show(Screen::Outdated {
            versions: after,
            restarted,
            program,
        }),
        _ => next,
    }
}

/// The versions of the daemon and the app, if they differ. Which one is newer
/// can't be told from every version, so nothing assumes it.
pub fn differing(status: &Status) -> Option<Versions> {
    let versions = Versions {
        running: status.version.clone().unwrap_or_default(),
        bundled: status.cli_version.clone(),
    };
    (versions.running != versions.bundled).then_some(versions)
}

fn daemon_url(status: &Status) -> Result<Url, Screen> {
    let raw = status.url.as_deref().unwrap_or_default();
    match Url::parse(raw) {
        Ok(url) if url.scheme() == "http" && url.host_str() == Some("127.0.0.1") => Ok(url),
        _ => Err(Screen::Failed {
            reason: format!("the daemon has an unexpected address: {raw:?}"),
        }),
    }
}

/// Where to open the daemon at `base`: on the page the user was on, if any.
pub fn landing(mut base: Url, last: Option<&Url>) -> Url {
    if let Some(last) = last {
        base.set_path(last.path());
        base.set_query(last.query());
        base.set_fragment(last.fragment());
    }
    base
}

/// What to do when the daemon of an open page no longer takes connections.
#[derive(Debug, PartialEq)]
pub enum Lost {
    Wait,
    /// It is back, and the page notices by itself.
    Stay,
    /// It is back at another address.
    Move(Url),
    /// Return to the start screen.
    Leave,
}

pub fn lost(status: &Result<Status, Failure>, page: &Url, gone_for: Duration) -> Lost {
    if let Ok(status) = status {
        if status.state == State::Running {
            if let Ok(url) = daemon_url(status) {
                return if url.origin() == page.origin() {
                    Lost::Stay
                } else {
                    Lost::Move(landing(url, Some(page)))
                };
            }
        }
    }
    if gone_for < GRACE {
        Lost::Wait
    } else {
        Lost::Leave
    }
}

/// The address of the start screen. Tauri has another one where the system's
/// browser engine can't take a scheme of its own.
#[cfg(not(windows))]
pub const START: &str = "tauri://localhost/";
#[cfg(windows)]
pub const START: &str = "http://tauri.localhost/";

/// What the window shows. The app sets it before it navigates.
#[derive(Clone, Debug, PartialEq)]
pub enum View {
    Start,
    Daemon(Url),
}

#[derive(Debug, PartialEq)]
pub enum Navigation {
    Allow,
    /// Open it in the user's browser instead.
    Browser,
    Refuse,
}

/// Whether the window may go to `to`.
pub fn navigation(view: &View, to: &Url) -> Navigation {
    let allowed = match view {
        View::Start => {
            let start = Url::parse(START).expect("START is a URL");
            // An origin says nothing about a scheme that isn't the web's.
            (to.scheme(), to.host(), to.port()) == (start.scheme(), start.host(), start.port())
        }
        View::Daemon(page) => to.origin() == page.origin(),
    };
    if allowed {
        Navigation::Allow
    } else {
        elsewhere(view, to)
    }
}

/// What to do with a link that doesn't open in the window.
pub fn elsewhere(view: &View, to: &Url) -> Navigation {
    match (view, to.scheme()) {
        (View::Daemon(_), "http" | "https") => Navigation::Browser,
        _ => Navigation::Refuse,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn url(s: &str) -> Url {
        Url::parse(s).unwrap()
    }

    fn status(state: State) -> Status {
        Status {
            state,
            url: (state != State::Stopped).then(|| "http://127.0.0.1:7331".into()),
            version: (state != State::Stopped).then(|| "v1".into()),
            log_path: "/log".into(),
            cli_version: "v1".into(),
            temporary: false,
        }
    }

    fn none() -> Versions {
        Versions::default()
    }

    #[test]
    fn connects_to_a_running_daemon() {
        assert_eq!(
            next(&status(State::Running), &none(), false),
            Next::Connect(url("http://127.0.0.1:7331/"))
        );
    }

    #[test]
    fn offers_to_start_a_stopped_one() {
        for lost in [false, true] {
            assert_eq!(
                next(&status(State::Stopped), &none(), lost),
                Next::Show(Screen::Stopped { lost })
            );
        }
        let misplaced = Status {
            temporary: true,
            ..status(State::Stopped)
        };
        assert_eq!(
            next(&misplaced, &none(), false),
            Next::Show(Screen::Misplaced)
        );
    }

    #[test]
    fn shows_one_that_does_not_answer() {
        let Next::Show(Screen::NotAnswering { log_path }) =
            next(&status(State::NotAnswering), &none(), false)
        else {
            panic!()
        };
        assert_eq!(log_path, "/log");
    }

    #[test]
    fn asks_once_about_each_pair_of_versions() {
        let mut other = status(State::Running);
        other.cli_version = "v2".into();
        let Next::Show(Screen::Outdated { versions, .. }) = next(&other, &none(), false) else {
            panic!()
        };
        assert_eq!(versions, differing(&other).unwrap());
        let kept = versions;
        assert!(matches!(next(&other, &kept, false), Next::Connect(_)));

        other.cli_version = "v3".into();
        assert!(matches!(next(&other, &kept, false), Next::Show(_)));

        // It would restart it from a disk image.
        other.temporary = true;
        assert!(matches!(next(&other, &kept, false), Next::Connect(_)));
    }

    #[test]
    fn keeps_the_explanation_while_nothing_changes() {
        let stopped = || Next::Show(Screen::Stopped { lost: false });
        let failed = Screen::Failed {
            reason: "the port is taken".into(),
        };
        assert_eq!(explained(stopped(), None), stopped());
        assert_eq!(
            explained(stopped(), Some(failed.clone())),
            Next::Show(failed.clone())
        );
        let connect = || Next::Connect(url("http://127.0.0.1:7331"));
        assert_eq!(explained(connect(), Some(failed)), connect());

        let outdated = |running: &str, restarted| Screen::Outdated {
            versions: Versions {
                running: running.into(),
                bundled: "v2".into(),
            },
            restarted,
            program: String::new(),
        };
        let offer = || Next::Show(outdated("v1", false));
        assert_eq!(
            explained(offer(), Some(outdated("v1", true))),
            Next::Show(outdated("v1", true))
        );
        assert_eq!(explained(offer(), Some(outdated("v0", true))), offer());
    }

    #[test]
    fn connects_only_to_this_computer() {
        for bad in [None, Some("https://example.com/"), Some("file:///etc")] {
            let mut s = status(State::Running);
            s.url = bad.map(Into::into);
            assert!(
                matches!(next(&s, &none(), false), Next::Show(Screen::Failed { .. })),
                "{bad:?}"
            );
        }
    }

    #[test]
    fn returns_to_the_last_page() {
        let base = url("http://127.0.0.1:8000");
        let last = url("http://127.0.0.1:7331/projects/WEB?q=a#b");
        assert_eq!(
            landing(base.clone(), Some(&last)).as_str(),
            "http://127.0.0.1:8000/projects/WEB?q=a#b"
        );
        assert_eq!(landing(base, None).as_str(), "http://127.0.0.1:8000/");
    }

    #[test]
    fn waits_before_leaving_a_page() {
        let page = url("http://127.0.0.1:7331/projects/WEB");
        let soon = Duration::from_secs(1);
        let stopped = Ok(status(State::Stopped));
        assert_eq!(lost(&stopped, &page, soon), Lost::Wait);
        assert_eq!(lost(&stopped, &page, GRACE), Lost::Leave);
        let starting = Ok(status(State::NotAnswering));
        assert_eq!(lost(&starting, &page, soon), Lost::Wait);
        assert_eq!(lost(&starting, &page, GRACE), Lost::Leave);

        let back = Ok(status(State::Running));
        assert_eq!(lost(&back, &page, soon), Lost::Stay);
        let elsewhere = url("http://127.0.0.1:9000/projects/WEB");
        assert_eq!(lost(&back, &elsewhere, soon), Lost::Move(page));
    }

    #[test]
    fn stays_on_the_daemons_origin() {
        let other = if cfg!(windows) {
            "tauri://localhost/"
        } else {
            "http://tauri.localhost/"
        };
        let daemon = View::Daemon(url("http://127.0.0.1:7331/projects/WEB"));
        for (view, to, want) in [
            (&View::Start, START, Navigation::Allow),
            (&View::Start, other, Navigation::Refuse),
            (&View::Start, "https://example.com", Navigation::Refuse),
            (&daemon, "http://127.0.0.1:7331/x?y#z", Navigation::Allow),
            (&daemon, "http://127.0.0.1:7332/", Navigation::Browser),
            (&daemon, "http://localhost:7331/", Navigation::Browser),
            (
                &daemon,
                "http://127.0.0.1:7331@evil.com/",
                Navigation::Browser,
            ),
            (&daemon, "https://example.com/", Navigation::Browser),
            (&daemon, "tauri://localhost/", Navigation::Refuse),
            (&daemon, "file:///Applications", Navigation::Refuse),
            (&daemon, "javascript:alert(1)", Navigation::Refuse),
            (&daemon, "data:text/html,hi", Navigation::Refuse),
            (&daemon, "ssh://example.com", Navigation::Refuse),
            (&daemon, "about:blank", Navigation::Refuse),
        ] {
            assert_eq!(navigation(view, &url(to)), want, "{to}");
        }
        // A new window on the daemon's origin is a link to elsewhere, too.
        let same = url("http://127.0.0.1:7331/x");
        assert_eq!(elsewhere(&daemon, &same), Navigation::Browser);
    }

    /// Only the start screen may call commands: a page from the daemon must
    /// never get any.
    #[test]
    fn gives_remote_pages_no_permissions() {
        let capability: serde_json::Value =
            serde_json::from_str(include_str!("../capabilities/start.json")).unwrap();
        assert_eq!(capability.get("remote"), None);
        let config: serde_json::Value =
            serde_json::from_str(include_str!("../tauri.conf.json")).unwrap();
        assert_eq!(
            config["app"]["security"]["capabilities"],
            serde_json::json!(["start"])
        );
    }
}
