"""Device readiness only. No app is opened and no screen input is generated."""

from __future__ import annotations

from typing import TYPE_CHECKING

from adb_client import AdbClient, AdbError, validate_host_port, validate_serial

if TYPE_CHECKING:
    from main import Payload


def route_reachable(client: AdbClient, serial: str, host_port: str) -> bool:
    # sing-box mixed accepts the SOCKS5 greeting. No CONNECT or external request is sent.
    host, port = validate_host_port(host_port).rsplit(":", 1)
    probe = rf"(printf '\005\001\000'; sleep 1) | toybox nc -w 4 {host} {port}"
    return client.exec_text(["shell", probe], serial, timeout=9) == "\x05\x00"


def readiness(client: AdbClient, p: Payload, *, apply_proxy: bool) -> dict:
    serial = validate_serial(p.serial)
    address = validate_host_port(p.host_port)
    checks = []
    result = {"status": "FAILED", "checks": checks}
    key = "identity"
    try:
        actual = client.exec_text(["get-serialno"], serial, timeout=8).strip()
        model = client.exec_text(["shell", "getprop", "ro.product.model"], serial, timeout=8).strip()
        if actual != serial or not model or model.replace(" ", "_") != p.model.replace(" ", "_"):
            raise AdbError("Повторіть сканування")
        checks.append({"key": key, "status": "ok"})

        key = "battery"
        bat, temp = client.get_battery_and_temp(serial)
        result.update(battery_pct=bat, temperature_c=temp)
        if bat is None or temp is None or bat < p.min_battery_pct or temp > p.max_temp_c:
            raise AdbError("Перевірте заряд і температуру")
        checks.append({"key": key, "status": "ok"})

        key = "wifi_proxy"
        if apply_proxy:
            client.set_wifi_proxy(serial, address)
        else:
            client.restore_tunnel(serial, address)
        if not client.proxy_matches(serial, address):
            raise AdbError("Налаштування проксі не збігаються")
        checks.append({"key": key, "status": "ok"})

        key = "route"
        if not route_reachable(client, serial, address):
            raise AdbError("Шлюз недоступний")
        checks.append({"key": key, "status": "ok"})
        result["status"] = "OK"
    except AdbError:
        checks.append({"key": key, "status": "fail"})
    return result


def warmup(client: AdbClient, p: Payload) -> dict:
    return readiness(client, p, apply_proxy=False)
