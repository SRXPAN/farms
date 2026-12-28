//! The real capabilities against the real origins. Tauri refuses a command of a page on 127.0.0.1
//! unless a capability names it, and the page then only sees a rejected promise.

use tauri::ipc::{CallbackFn, InvokeBody};
use tauri::test::{get_ipc_response, mock_builder, INVOKE_KEY};
use tauri::webview::InvokeRequest;
use tauri::WebviewWindowBuilder;

const WORKBENCH: &str = "http://127.0.0.1:8081/?shell=1#system/build";
const SHELL_PAGE: &str = "http://tauri.localhost/settings.html";

/// Commands named in `invoke('…')`, `read('…')` or `act('…')` of a page script.
fn called(script: &str) -> Vec<String> {
    let mut found = Vec::new();
    for marker in ["invoke('", "read('", "act('"] {
        for part in script.split(marker).skip(1) {
            let name = part.split('\'').next().unwrap_or_default();
            if !name.is_empty() && name.chars().all(|c| c.is_ascii_lowercase() || c == '_') {
                found.push(name.to_string());
            }
        }
    }
    found.sort();
    found.dedup();
    found
}

#[test]
fn every_page_reaches_its_commands_and_nothing_more() {
    let app = mock_builder()
        .invoke_handler(|invoke| {
            invoke.resolver.resolve("reached");
            true
        })
        .build(tauri::generate_context!(test = true))
        .unwrap();
    let window = WebviewWindowBuilder::new(&app, "main", Default::default()).build().unwrap();
    let reach = |url: &str, cmd: &str| {
        let request = InvokeRequest {
            cmd: cmd.into(),
            callback: CallbackFn(0),
            error: CallbackFn(1),
            url: url.parse().unwrap(),
            body: InvokeBody::default(),
            headers: Default::default(),
            invoke_key: INVOKE_KEY.to_string(),
        };
        get_ipc_response(&window, request).map(|_| ())
    };
    let bridge = called(include_str!("../../../internal/server/web/js/sys_build_desktop.js"));
    let tab = called(include_str!("../../../internal/server/web/js/sys_build.js"));
    let updates = called(include_str!("../../../internal/server/web/js/sys_updates.js"));
    assert!(updates.contains(&"install_update".to_string()));
    assert!(bridge.contains(&"settings_info".to_string()) && tab.contains(&"update_core".to_string()));
    for cmd in bridge.iter().chain(&tab).chain(&updates) {
        assert_eq!(reach(WORKBENCH, cmd), Ok(()), "{cmd} is refused for the Workbench");
        assert!(reach("http://192.168.0.5:8081/", cmd).is_err(), "{cmd} is open to another host");
    }
    for script in [include_str!("../../ui/settings.js"), include_str!("../../ui/splash.js")] {
        for cmd in called(script) {
            assert_eq!(reach(SHELL_PAGE, &cmd), Ok(()), "{cmd} is refused for a bundled page");
        }
    }
    assert!(reach(WORKBENCH, "open_logs").is_err(), "the Workbench has no use for this command");
}
