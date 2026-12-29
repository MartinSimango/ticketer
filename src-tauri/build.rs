fn main() {
    // Naming the commands makes Tauri refuse them to every page that
    // capabilities/start.json doesn't cover.
    let commands = tauri_build::AppManifest::new().commands(&["check", "start", "restart", "keep"]);
    tauri_build::try_build(tauri_build::Attributes::new().app_manifest(commands))
        .expect("can't prepare the Tauri build");
}
