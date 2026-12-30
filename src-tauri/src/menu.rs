//! The Mac's menu bar, with an item that installs the command. Windows and Linux
//! get the command with the app, and their windows need no menu.

use std::thread;

use objc2_app_kit::NSAlert;
use objc2_foundation::NSString;
use tauri::menu::{Menu, MenuItem, MenuItemKind};
use tauri::{AppHandle, Builder, Manager, Wry};

use crate::Shell;

const LINK_ITEM: &str = "link";

pub fn with_menu(builder: Builder<Wry>) -> Builder<Wry> {
    builder.menu(menu).on_menu_event(|app, event| {
        if event.id() == LINK_ITEM {
            link_command(app);
        }
    })
}

fn link_command(app: &AppHandle) {
    let app = app.clone();
    thread::spawn(move || {
        let (title, text) = match app.state::<Shell>().cli.link() {
            Ok(link) => ("The ticketer command is installed", link.message),
            Err(failure) => ("Can't install the ticketer command", failure.message),
        };
        let _ = app.run_on_main_thread(move || alert(title, &text));
    });
}

fn alert(title: &str, text: &str) {
    let main = objc2::MainThreadMarker::new().expect("alerts run on the main thread");
    let alert = NSAlert::new(main);
    alert.setMessageText(&NSString::from_str(title));
    alert.setInformativeText(&NSString::from_str(text));
    alert.runModal();
}

/// Tauri's usual menu, which has copy and paste, and the app's own item.
fn menu(app: &AppHandle) -> tauri::Result<Menu<Wry>> {
    let menu = Menu::default(app)?;
    if let Some(MenuItemKind::Submenu(first)) = menu.items()?.first() {
        let label = "Install “ticketer” Command in PATH";
        first.insert(
            &MenuItem::with_id(app, LINK_ITEM, label, true, None::<&str>)?,
            1,
        )?;
    }
    Ok(menu)
}
