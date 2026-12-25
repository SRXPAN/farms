//! Minimal loopback HTTP/1.0 client: readiness probe, identity check, token shutdown and
//! port choice. HTTP/1.0 keeps the Go server from chunking, so a reply is read to EOF.

use std::io::{self, Read, Write};
use std::net::{Ipv4Addr, SocketAddr, TcpListener, TcpStream};
use std::ops::RangeInclusive;
use std::path::Path;
use std::time::Duration;

use serde_json::Value;

pub const PORTS: RangeInclusive<u16> = 8080..=8099;

#[derive(Debug, PartialEq)]
pub struct Reply {
    pub status: u16,
    pub body: String,
}

#[derive(Debug, PartialEq)]
pub struct Health {
    pub port: u16,
    pub root: String,
    pub version: String,
    pub commit: String,
}

#[derive(Debug, PartialEq)]
pub enum Slot {
    /// Start our own factory.exe on this free port.
    Free(u16),
    /// A Workbench of the same farm already answers here: show it, do not start a second core.
    Attach(u16),
}

fn addr(port: u16) -> SocketAddr {
    SocketAddr::from((Ipv4Addr::LOCALHOST, port))
}

pub fn request(port: u16, method: &str, path: &str, headers: &[(&str, &str)], timeout: Duration) -> io::Result<Reply> {
    let mut stream = TcpStream::connect_timeout(&addr(port), timeout)?;
    stream.set_read_timeout(Some(timeout))?;
    stream.set_write_timeout(Some(timeout))?;
    let mut head = format!("{method} {path} HTTP/1.0\r\nHost: 127.0.0.1:{port}\r\nConnection: close\r\n");
    for (name, value) in headers {
        head.push_str(&format!("{name}: {value}\r\n"));
    }
    if method != "GET" {
        head.push_str("Content-Length: 0\r\n");
    }
    head.push_str("\r\n");
    stream.write_all(head.as_bytes())?;
    let mut raw = Vec::new();
    Read::by_ref(&mut stream).take(1 << 20).read_to_end(&mut raw)?;
    parse_reply(&raw).ok_or_else(|| io::Error::new(io::ErrorKind::InvalidData, "некоректна HTTP-відповідь"))
}

pub fn parse_reply(raw: &[u8]) -> Option<Reply> {
    let split = raw.windows(4).position(|w| w == b"\r\n\r\n")?;
    let head = std::str::from_utf8(&raw[..split]).ok()?;
    let status = head.lines().next()?.split_whitespace().nth(1)?.parse().ok()?;
    let body = String::from_utf8_lossy(&raw[split + 4..]).into_owned();
    Some(Reply { status, body })
}

pub fn parse_health(reply: &Reply) -> Option<Health> {
    if reply.status != 200 {
        return None;
    }
    let v: Value = serde_json::from_str(&reply.body).ok()?;
    if v.get("ok")?.as_bool() != Some(true) {
        return None;
    }
    Some(Health {
        port: v.get("port").and_then(Value::as_u64).and_then(|p| u16::try_from(p).ok()).unwrap_or(0),
        root: v.get("root").and_then(Value::as_str).unwrap_or_default().to_string(),
        version: v.get("version").and_then(Value::as_str).unwrap_or_default().to_string(),
        commit: v.get("commit").and_then(Value::as_str).unwrap_or_default().to_string(),
    })
}

/// /api/info exists in every Workbench build, so it identifies older cores too.
pub fn info_root(reply: &Reply) -> Option<String> {
    if reply.status != 200 {
        return None;
    }
    let v: Value = serde_json::from_str(&reply.body).ok()?;
    Some(v.get("root")?.as_str()?.to_string())
}

pub fn health(port: u16) -> Option<Health> {
    parse_health(&request(port, "GET", "/api/health", &[], Duration::from_millis(1500)).ok()?)
}

pub fn serves_root(port: u16, root: &Path) -> bool {
    request(port, "GET", "/api/info", &[], Duration::from_millis(1500))
        .ok()
        .and_then(|r| info_root(&r))
        .is_some_and(|reported| crate::paths::same_root(&reported, root))
}

/// Ready means /api/health says ok; a core without that endpoint (older build) is ready
/// as soon as /api/info names our root.
pub fn ready(port: u16, root: &Path) -> bool {
    match request(port, "GET", "/api/health", &[], Duration::from_millis(1500)) {
        Ok(reply) if reply.status == 404 => serves_root(port, root),
        Ok(reply) => parse_health(&reply).is_some(),
        Err(_) => false,
    }
}

pub fn shutdown(port: u16, token: &str) -> bool {
    let headers = [("X-Factory-UI", "1"), ("X-Factory-Token", token)];
    request(port, "POST", "/api/system/shutdown", &headers, Duration::from_secs(3)).is_ok_and(|r| r.status == 202)
}

/// Something listens (any address) → busy; otherwise free if we can bind 127.0.0.1 ourselves.
pub fn port_free(port: u16) -> bool {
    if TcpStream::connect_timeout(&addr(port), Duration::from_millis(150)).is_ok() {
        return false;
    }
    TcpListener::bind(addr(port)).is_ok()
}

/// A running core of the same farm anywhere in the range wins (the scheduler lock allows only
/// one); otherwise the first free port, preferring 8080.
pub fn choose_slot(ports: RangeInclusive<u16>, free: impl Fn(u16) -> bool, ours: impl Fn(u16) -> bool) -> Option<Slot> {
    let mut first_free = None;
    for port in ports {
        if free(port) {
            first_free.get_or_insert(port);
        } else if ours(port) {
            return Some(Slot::Attach(port));
        }
    }
    first_free.map(Slot::Free)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::thread;

    fn reply(status: u16, body: &str) -> Reply {
        Reply { status, body: body.to_string() }
    }

    #[test]
    fn parses_status_and_body() {
        let raw = b"HTTP/1.0 202 Accepted\r\nContent-Type: application/json\r\n\r\n{\"ok\":true}\n";
        assert_eq!(parse_reply(raw), Some(reply(202, "{\"ok\":true}\n")));
        assert_eq!(parse_reply(b"garbage"), None);
        assert_eq!(parse_reply(b"HTTP/1.0 abc\r\n\r\n"), None);
    }

    #[test]
    fn health_needs_200_and_ok_true() {
        let body = r#"{"ok":true,"version":"1.0.0-rc6","commit":"5128802380e7","root":"C:\\SRX\\farms","port":8081,"db_migration":"0024"}"#;
        let h = parse_health(&reply(200, body)).unwrap();
        assert_eq!((h.port, h.root.as_str(), h.version.as_str()), (8081, r"C:\SRX\farms", "1.0.0-rc6"));
        assert_eq!(h.commit, "5128802380e7");
        assert_eq!(parse_health(&reply(503, body)), None);
        assert_eq!(parse_health(&reply(200, r#"{"ok":false}"#)), None);
        assert_eq!(parse_health(&reply(200, "<html>")), None);
        assert_eq!(info_root(&reply(200, r#"{"root":"D:\\farm"}"#)), Some(r"D:\farm".into()));
        assert_eq!(info_root(&reply(404, "not found")), None);
    }

    #[test]
    fn slot_prefers_running_farm_then_first_free_port() {
        assert_eq!(choose_slot(8080..=8099, |_| true, |_| false), Some(Slot::Free(8080)));
        assert_eq!(choose_slot(8080..=8099, |p| p != 8080, |_| false), Some(Slot::Free(8081)));
        assert_eq!(choose_slot(8080..=8099, |p| p != 8083, |p| p == 8083), Some(Slot::Attach(8083)));
        assert_eq!(choose_slot(8080..=8099, |_| false, |_| false), None);
    }

    #[test]
    fn live_probe_reads_health_and_sees_busy_port() {
        let listener = TcpListener::bind(addr(0)).unwrap();
        let port = listener.local_addr().unwrap().port();
        assert!(!port_free(port));
        let server = thread::spawn(move || {
            // The busy-port probe connects first; answer only the real HTTP request.
            for stream in listener.incoming().take(2) {
                let mut stream = stream.unwrap();
                let mut buf = [0u8; 1024];
                let n = stream.read(&mut buf).unwrap_or(0);
                if n == 0 {
                    continue;
                }
                let req = String::from_utf8_lossy(&buf[..n]).to_string();
                assert!(req.starts_with("GET /api/health HTTP/1.0\r\n") && req.contains("Host: 127.0.0.1:"));
                let body = format!("{{\"ok\":true,\"version\":\"t\",\"root\":\"C:\\\\farm\",\"port\":{port}}}");
                let _ = write!(stream, "HTTP/1.0 200 OK\r\nContent-Length: {}\r\n\r\n{body}", body.len());
                return;
            }
        });
        let h = health(port).expect("health");
        assert_eq!((h.port, h.root.as_str()), (port, r"C:\farm"));
        server.join().unwrap();
    }
}
