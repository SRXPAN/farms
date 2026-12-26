fn main() {
    for icon in ["icons/icon.ico", "icons/32x32.png", "icons/128x128.png", "icons/128x128@2x.png", "icons/icon.png"] {
        println!("cargo:rerun-if-changed={icon}");
    }
    tauri_build::build()
}
