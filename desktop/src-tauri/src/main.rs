// Release builds are GUI apps: no console window flashes when Frankenstein.exe starts.
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

fn main() {
    frankenstein_lib::run()
}
