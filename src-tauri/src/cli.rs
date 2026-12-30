//! Asks the bundled `ticketer` about the daemon. It finds the daemon, starts
//! it and explains failures, so that none of that is repeated here.

use std::ffi::OsStr;
use std::path::PathBuf;
use std::process::{Command, Stdio};

use serde::de::DeserializeOwned;
use serde::Deserialize;

#[derive(Clone, Copy, Debug, Deserialize, PartialEq)]
#[serde(rename_all = "snake_case")]
pub enum State {
    Running,
    NotAnswering,
    Stopped,
}

/// What `ticketer daemon status --json` prints, and start and restart too.
#[derive(Clone, Debug, Deserialize, PartialEq)]
pub struct Status {
    pub state: State,
    pub url: Option<String>,
    pub version: Option<String>,
    pub log_path: String,
    /// The version of the bundled `ticketer`.
    pub cli_version: String,
    /// Whether the app is somewhere it won't stay, such as its disk image.
    pub temporary: bool,
}

/// What `ticketer link --json` prints.
#[cfg(target_os = "macos")]
#[derive(Debug, Deserialize)]
pub struct Link {
    pub message: String,
}

/// Why a command failed, for people. It goes to stderr as JSON.
#[derive(Clone, Debug, Deserialize, PartialEq)]
pub struct Failure {
    pub message: String,
}

pub struct Cli {
    pub program: PathBuf,
}

impl Cli {
    /// The `ticketer` next to this executable, where Tauri puts it.
    pub fn bundled() -> std::io::Result<Self> {
        let name = format!("ticketer{}", std::env::consts::EXE_SUFFIX);
        let program = std::env::current_exe()?.with_file_name(name);
        Ok(Self { program })
    }

    /// `command` is status, start or restart. The last two can take a while.
    pub fn daemon(&self, command: &str) -> Result<Status, Failure> {
        self.run(&["daemon", command, "--json"])
    }

    #[cfg(target_os = "macos")]
    pub fn link(&self) -> Result<Link, Failure> {
        self.run(&["link", "--json"])
    }

    fn run<T: DeserializeOwned>(&self, args: &[&str]) -> Result<T, Failure> {
        let output = command(&self.program)
            .args(args)
            .stdin(Stdio::null())
            .output()
            .map_err(|e| Failure {
                message: format!("can't run {}: {e}", self.program.display()),
            })?;
        parse(&output.stdout, &output.stderr)
    }
}

/// A command that opens no terminal window, which Windows does for a program
/// such as `ticketer`.
pub fn command(program: impl AsRef<OsStr>) -> Command {
    #[allow(unused_mut)]
    let mut command = Command::new(program);
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        const CREATE_NO_WINDOW: u32 = 0x0800_0000;
        command.creation_flags(CREATE_NO_WINDOW);
    }
    command
}

/// Reads what a command printed. The exit code adds nothing: status has one for
/// a stopped daemon, but its answer says that too.
fn parse<T: DeserializeOwned>(stdout: &[u8], stderr: &[u8]) -> Result<T, Failure> {
    serde_json::from_slice(stdout).map_err(|e| {
        serde_json::from_slice(stderr).unwrap_or_else(|_| Failure {
            message: format!(
                "ticketer gave no usable answer ({e})\n{}",
                String::from_utf8_lossy(stderr)
            ),
        })
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn reads_the_status() {
        let running = br#"{"state":"running","url":"http://127.0.0.1:7331","pid":42,"version":"v1",
            "started_at":"2026-12-29T10:00:00Z","at_login":false,"data_dir":"/d","log_path":"/d/l",
            "cli_version":"v2","temporary":false}"#;
        let status: Status = parse(running, b"").unwrap();
        assert_eq!(status.state, State::Running);
        assert_eq!(status.url.as_deref(), Some("http://127.0.0.1:7331"));
        assert_eq!(status.version.as_deref(), Some("v1"));
        assert_eq!(status.cli_version, "v2");

        let stopped = br#"{"state":"stopped","log_path":"/l","cli_version":"v2","temporary":true}"#;
        let status: Status = parse(stopped, b"").unwrap();
        assert_eq!(status.state, State::Stopped);
        assert_eq!(status.url, None);
        assert!(status.temporary);
    }

    #[test]
    fn reads_failures() {
        let failure =
            |stdout: &[u8], stderr: &[u8]| parse::<Status>(stdout, stderr).unwrap_err().message;
        let taken = br#"{"code":"error","message":"the port is taken\nLog: /l"}"#;
        assert_eq!(failure(b"", taken), "the port is taken\nLog: /l");
        let crash = failure(b"", b"panic: oh no");
        assert!(crash.contains("panic: oh no"), "{crash}");
        failure(br#"{"state":"something new"}"#, b"");
    }

    #[test]
    fn says_what_it_cannot_run() {
        let cli = Cli {
            program: "/nowhere/ticketer".into(),
        };
        let error = cli.daemon("status").unwrap_err().message;
        assert!(error.starts_with("can't run /nowhere/ticketer"), "{error}");
    }
}
