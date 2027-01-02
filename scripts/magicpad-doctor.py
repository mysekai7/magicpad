#!/usr/bin/env python3
"""Read-only MagicPad health diagnostics.

This module intentionally uses only the Python standard library.  It can parse
an archived lifecycle log offline or probe the running Mac and Kindle without
modifying either system.
"""

from __future__ import annotations

import argparse
import dataclasses
import datetime as _dt
import json
import ipaddress
import os
import pathlib
import re
import subprocess
from typing import Any, Iterable


EVENT_NAMES = {"move", "click_l", "click_r", "click_m", "scroll", "pinch", "swipe", "drag", "shortcut"}
DIAG_NAMES = {
    "spike_drop", "syn_drop", "shield_break", "drag_lock", "drag_lock_to",
    "rclick_rebase", "pre2f_drop", "scroll_rejoin", "hold_select", "untap_1f", "untap_2f", "untap_3f",
}


@dataclasses.dataclass
class Stats:
    frames: int = 0
    hz: float = 0.0
    dt_avg_ms: float = 0.0
    dt_max_ms: float = 0.0
    events: dict[str, int] = dataclasses.field(default_factory=dict)
    untapped: int = 0
    taps: int = 0
    tap_avg_ms: float = 0.0
    tap_max_ms: float = 0.0
    travel_avg_px: float = 0.0
    travel_max_px: float = 0.0
    diag: dict[str, int] = dataclasses.field(default_factory=dict)

    def to_dict(self) -> dict[str, Any]:
        return dataclasses.asdict(self)


@dataclasses.dataclass
class PowerTransition:
    timestamp: _dt.datetime | None
    from_state: str
    to_state: str
    transport: str
    frames: int

    def to_dict(self) -> dict[str, Any]:
        return {
            "timestamp": self.timestamp.isoformat() if self.timestamp else None,
            "from": self.from_state,
            "to": self.to_state,
            "transport": self.transport,
            "frames": self.frames,
        }


@dataclasses.dataclass
class Session:
    start: _dt.datetime | None = None
    rotate: int | None = None
    links: list[dict[str, Any]] = dataclasses.field(default_factory=list)
    usb: list[dict[str, Any]] = dataclasses.field(default_factory=list)
    powers: list[PowerTransition] = dataclasses.field(default_factory=list)
    stats: list[Stats] = dataclasses.field(default_factory=list)
    stop_reason: str | None = None
    partial: bool = False
    end: _dt.datetime | None = None

    @property
    def latest_stats(self) -> Stats | None:
        return self.stats[-1] if self.stats else None

    def to_dict(self) -> dict[str, Any]:
        return {
            "start": self.start.isoformat() if self.start else None,
            "end": self.end.isoformat() if self.end else None,
            "rotate": self.rotate,
            "partial": self.partial,
            "links": self.links,
            "usb": self.usb,
            "powers": [item.to_dict() for item in self.powers],
            "stats": [item.to_dict() for item in self.stats],
            "stop_reason": self.stop_reason,
        }


def _parse_timestamp(line: str) -> _dt.datetime | None:
    token = line.split(None, 1)[0] if line.split(None, 1) else ""
    if "T" not in token:
        return None
    try:
        value = _dt.datetime.fromisoformat(token.replace("Z", "+00:00"))
        if value.tzinfo is None:
            value = value.replace(tzinfo=_dt.timezone.utc)
        return value
    except ValueError:
        return None


def _event_and_fields(line: str) -> tuple[str | None, dict[str, str], _dt.datetime | None]:
    match = re.search(r"(?:^|\s)event=([A-Za-z0-9_-]+)(?:\s|$)", line)
    if not match:
        return None, {}, _parse_timestamp(line)
    event = match.group(1)
    fields: dict[str, str] = {}
    for token in line[match.end():].split():
        if "=" not in token:
            continue
        key, value = token.split("=", 1)
        if key and value:
            fields[key] = value
    return event, fields, _parse_timestamp(line)


def _int(value: str | None, default: int = 0) -> int:
    try:
        return int(value) if value is not None else default
    except (TypeError, ValueError):
        return default


def _float(value: str | None, default: float = 0.0) -> float:
    try:
        return float(value) if value is not None else default
    except (TypeError, ValueError):
        return default


def _parse_counter_list(value: str | None, allowed: Iterable[str]) -> dict[str, int]:
    result: dict[str, int] = {}
    if not value:
        return result
    allowed_set = set(allowed)
    for item in value.split(","):
        if ":" not in item:
            continue
        key, raw = item.split(":", 1)
        if key not in allowed_set:
            continue
        try:
            result[key] = int(raw)
        except ValueError:
            continue
    return result


def _parse_stats(fields: dict[str, str]) -> Stats | None:
    # A stats line with no recognized numeric field is considered malformed.
    recognized = {"frames", "hz", "dt_avg_ms", "dt_max_ms", "untapped", "taps", "tap_avg_ms", "tap_max_ms", "travel_avg_px", "travel_max_px", "events", "diag"}
    if not recognized.intersection(fields):
        return None
    return Stats(
        frames=max(0, _int(fields.get("frames"))),
        hz=max(0.0, _float(fields.get("hz"))),
        dt_avg_ms=max(0.0, _float(fields.get("dt_avg_ms"))),
        dt_max_ms=max(0.0, _float(fields.get("dt_max_ms"))),
        events=_parse_counter_list(fields.get("events"), EVENT_NAMES),
        untapped=max(0, _int(fields.get("untapped"))),
        taps=max(0, _int(fields.get("taps"))),
        tap_avg_ms=max(0.0, _float(fields.get("tap_avg_ms"))),
        tap_max_ms=max(0.0, _float(fields.get("tap_max_ms"))),
        travel_avg_px=max(0.0, _float(fields.get("travel_avg_px"))),
        travel_max_px=max(0.0, _float(fields.get("travel_max_px"))),
        diag=_parse_counter_list(fields.get("diag"), DIAG_NAMES),
    )


def parse_log_text(text: str) -> list[Session]:
    """Parse lifecycle log text into chronological sessions.

    A compaction can leave a valid lifecycle suffix before the next start event.
    Such records are retained in a leading partial session instead of being
    discarded. Corrupt lines are ignored.
    """
    sessions: list[Session] = []
    current: Session | None = None
    last_timestamp: _dt.datetime | None = None
    last_transport = "UNKNOWN"
    last_frames = 0

    def ensure_partial(timestamp: _dt.datetime | None) -> Session:
        nonlocal current
        if current is None:
            current = Session(start=timestamp, partial=True)
            sessions.append(current)
        return current

    for raw in text.splitlines():
        line = raw.strip()
        if not line:
            continue
        event, fields, timestamp = _event_and_fields(line)
        if event is None:
            continue
        if timestamp is not None:
            last_timestamp = timestamp
        if event == "start":
            current = Session(start=timestamp, rotate=_int(fields.get("rotate"), 0), partial=False)
            sessions.append(current)
            last_transport = "UNKNOWN"
            last_frames = 0
            continue
        if current is None:
            current = ensure_partial(timestamp)
        if timestamp is not None:
            current.end = timestamp
        if event == "link":
            state = fields.get("state", "unknown")
            transport = fields.get("transport", "UNKNOWN").upper()
            if transport not in {"USB", "WIFI", "UNKNOWN"}:
                transport = "UNKNOWN"
            current.links.append({"timestamp": timestamp.isoformat() if timestamp else None, "state": state, "transport": transport})
            if state == "up":
                last_transport = transport
            elif state == "down":
                last_transport = transport
        elif event == "usb":
            current.usb.append({"timestamp": timestamp.isoformat() if timestamp else None, "online": _int(fields.get("online"), 0)})
        elif event == "power":
            item = PowerTransition(timestamp, fields.get("from", ""), fields.get("to", ""), last_transport, last_frames)
            current.powers.append(item)
        elif event == "stats":
            parsed = _parse_stats(fields)
            if parsed is not None:
                current.stats.append(parsed)
                last_frames = parsed.frames
        elif event == "stop":
            current.stop_reason = fields.get("reason", "unknown")
    if current is not None and current.end is None:
        current.end = last_timestamp
    return sessions


def _finding(severity: str, code: str, title: str, evidence: str, recommendation: str) -> dict[str, str]:
    return {"severity": severity, "code": code, "title": title, "evidence": evidence, "recommendation": recommendation}


def _state_value(state: dict[str, Any] | None, *keys: str, default: Any = None) -> Any:
    if not state:
        return default
    for key in keys:
        if key in state:
            return state[key]
    return default


def _flap_finding(sessions: list[Session]) -> dict[str, str] | None:
    if not sessions:
        return None
    latest = sessions[-1]
    candidates = [
        item for item in latest.powers
        if item.from_state == "disconnected_standby"
        and item.to_state == "active"
        and item.transport == "WIFI"
        and item.timestamp is not None
    ]
    candidates.sort(key=lambda item: item.timestamp or _dt.datetime.min.replace(tzinfo=_dt.timezone.utc))
    for index in range(len(candidates) - 2):
        group = candidates[index:index + 3]
        if group[-1].timestamp - group[0].timestamp > _dt.timedelta(hours=6):
            continue
        if all(group[pos].frames <= group[pos - 1].frames for pos in range(1, len(group))):
            return _finding(
                "warn", "darkwake_flap", "DarkWake reconnect flap detected",
                f"{len(group)} disconnected_standby→active Wi-Fi transitions within 6 hours in latest session with no frame increase",
                "Check the USBNetwork link and Kindle wake path. Reconnect the data cable and inspect whether the Kindle is receiving touch input.",
            )
    return None


def _select_gesture_session(sessions: list[Session]) -> tuple[Session | None, bool]:
    if not sessions:
        return None, False
    latest = sessions[-1]
    latest_stats = latest.latest_stats
    if latest_stats and latest_stats.frames >= 50:
        return latest, False
    for previous in reversed(sessions[:-1]):
        if previous.latest_stats and previous.latest_stats.frames >= 50:
            return previous, True
    return None, bool(latest_stats is None or latest_stats.frames < 50)


def _gesture_findings(sessions: list[Session]) -> list[dict[str, str]]:
    chosen, fallback = _select_gesture_session(sessions)
    findings: list[dict[str, str]] = []
    if fallback and chosen is not None and sessions:
        latest_frames = sessions[-1].latest_stats.frames if sessions[-1].latest_stats is not None else 0
        findings.append(_finding("info", "session_recent_restart", "Latest session has limited samples", f"Latest session has {latest_frames} frames, so gesture quality uses the previous session", "Let the current session collect at least 50 frames before judging gesture quality."))
    if chosen is None or chosen.latest_stats is None:
        return findings
    stats = chosen.latest_stats
    if stats.hz < 50.0:
        findings.append(_finding("warn", "low_frame_rate", "Touch frame rate is low", f"Measured {stats.hz:.1f} Hz", "Check host load, swap pressure, and the Kindle USBNetwork connection."))
    for name, title, rec in (
        ("spike_drop", "Touch spike drops detected", "Inspect touch timing and host load."),
        ("syn_drop", "Touch synchronization drops detected", "Inspect the Kindle touch device and USBNetwork stability."),
        ("drag_lock_to", "Drag-lock timeouts detected", "Review drag-lock timing and whether users are holding the gesture too long."),
    ):
        count = stats.diag.get(name, 0)
        if count > 0:
            findings.append(_finding("warn", name, title, f"{name}={count}", rec))
    for name, title in (
        ("pre2f_drop", "Pending cursor moves dropped before two-finger routing"),
        ("scroll_rejoin", "Scroll rejoin frames were guarded"),
    ):
        count = stats.diag.get(name, 0)
        if count > 0:
            findings.append(_finding("info", name, title, f"{name}={count}", "Review the guarded gesture transitions in session telemetry."))
    click_l = stats.events.get("click_l", 0)
    untap_1f = stats.diag.get("untap_1f", 0)
    denominator = click_l + untap_1f
    if denominator >= 20 and untap_1f / denominator > 0.03:
        findings.append(_finding("warn", "single_finger_tap_miss_rate", "Single-finger tap miss rate is high", f"untap_1f={untap_1f}, click_l={click_l}, miss rate={untap_1f / denominator:.1%}", "Review the tap shield threshold and touch timing."))
    if stats.travel_max_px >= 17.5:
        findings.append(_finding("info", "tap_travel_boundary", "Tap travel is near the shield boundary", f"travel_max_px={stats.travel_max_px:.1f}px", "Review rolled taps near the 18px tap-shield boundary."))
    if stats.tap_max_ms >= 325.0:
        findings.append(_finding("info", "tap_duration_boundary", "Tap duration is near the ceiling", f"tap_max_ms={stats.tap_max_ms:.1f}ms", "Review slow taps near the 340ms ceiling."))
    untap_2f = stats.diag.get("untap_2f", 0)
    click_r = stats.events.get("click_r", 0)
    if untap_2f >= 10 and untap_2f > click_r:
        findings.append(_finding("info", "two_finger_untap_review", "Two-finger untaps exceed right clicks", f"untap_2f={untap_2f}, click_r={click_r}", "Review whether this is intentional momentum braking or missed two-finger right clicks."))
    return findings


def _comparison_findings(sessions: list[Session]) -> list[dict[str, str]]:
    qualified = [session.latest_stats for session in sessions if session.latest_stats and session.latest_stats.frames >= 100]
    if len(qualified) < 2:
        return []
    previous, latest = qualified[-2], qualified[-1]
    previous_rate = previous.diag.get("untap_1f", 0) / max(1, previous.events.get("click_l", 0) + previous.diag.get("untap_1f", 0))
    latest_rate = latest.diag.get("untap_1f", 0) / max(1, latest.events.get("click_l", 0) + latest.diag.get("untap_1f", 0))
    delta_hz = latest.hz - previous.hz
    delta_rate_points = (latest_rate - previous_rate) * 100
    evidence = f"hz {previous.hz:.1f}→{latest.hz:.1f} ({delta_hz:+.1f}), untap_1f rate {previous_rate:.1%}→{latest_rate:.1%} ({delta_rate_points:+.1f}pp), tap_avg_ms {previous.tap_avg_ms:.1f}→{latest.tap_avg_ms:.1f}, travel_avg_px {previous.travel_avg_px:.1f}→{latest.travel_avg_px:.1f}"
    severity = "warn" if delta_hz <= -5.0 or delta_rate_points >= 2.0 else "info"
    return [_finding(severity, "session_comparison", "Session-over-session touch comparison", evidence, "Investigate frame timing and tap misses when the regression thresholds are exceeded.")]


def analyze(sessions: list[Session], mac_state: dict[str, Any] | None = None, kindle_state: dict[str, Any] | None = None) -> list[dict[str, str]]:
    findings: list[dict[str, str]] = []
    process_count = _state_value(mac_state, "process_count", "magicpad_processes", default=None)
    if process_count is None and mac_state and isinstance(mac_state.get("processes"), (list, tuple)) and mac_state.get("ps_ok", True):
        process_count = len(mac_state["processes"])
    if process_count is not None:
        process_count = int(process_count)
        if process_count == 0:
            findings.append(_finding("error", "mac_process_missing", "MagicPad Mac process is not running", "No MagicPad.app/Contents/MacOS/MagicPad process was found", "Start the MagicPad server and verify its Accessibility permission."))
        elif process_count > 1:
            findings.append(_finding("warn", "mac_process_duplicate", "Multiple MagicPad Mac processes are running", f"Found {process_count} matching processes", "Stop orphaned MagicPad processes and keep one server instance."))
    listener = _state_value(mac_state, "listener", default=None)
    if listener is False and (process_count is None or process_count > 0):
        findings.append(_finding("error", "mac_listener_missing", "MagicPad TCP listener is not active", "No LISTEN socket was found on the configured port", "Inspect the MagicPad server logs and restart the LaunchAgent if needed."))
    interface_up = _state_value(mac_state, "usb_interface_up", "usb_interface", "lan_interface_up", "lan_up", default=False)
    transport = str(_state_value(mac_state, "connection_transport", "transport", "peer_transport", default="")).upper()
    if interface_up and transport == "WIFI":
        findings.append(_finding("warn", "usb_stuck_on_wifi", "USBNetwork interface is active while MagicPad uses Wi-Fi", "A local 192.168.15.* interface is up and the active peer transport is WIFI", "Reconnect USBNetwork and verify the Kindle link before relying on Wi-Fi failover."))
    swap_pct = _state_value(mac_state, "swap_used_pct", "swap_used_percent", default=None)
    swap_mb = _state_value(mac_state, "swap_used_mb", "swap_used_mib", default=None)
    if swap_pct is not None and swap_mb is not None and float(swap_pct) >= 85.0 and float(swap_mb) >= 5120.0:
        findings.append(_finding("info", "host_swap_pressure", "Mac host swap pressure is high", f"swap used={float(swap_mb):.0f} MB ({float(swap_pct):.1f}%)", "High system-wide swap use can contribute to input lag. Close unused workloads and inspect memory pressure."))
    if kindle_state is not None:
        rotate = _state_value(kindle_state, "fb_rotate", "rotate", default=0)
        if rotate is not None and int(rotate) != 0:
            findings.append(_finding("warn", "kindle_rotation", "Kindle framebuffer rotation is non-zero", f"fb_rotate={rotate}", "Set the Kindle rotation to 0 and redeploy only after confirming the panel orientation."))
        rss = _state_value(kindle_state, "rss_kb", "vmrss_kb", "vmrss", default=None)
        if rss is not None and int(rss) > 30720:
            findings.append(_finding("warn", "kindle_memory", "Kindle client memory use is high", f"VmRSS={int(rss)} kB", "Restart the Kindle client during a maintenance window and inspect for a memory leak."))
        running = _state_value(kindle_state, "running", "magicpad_running", default=None)
        if running is False or (running is not None and int(running) == 0):
            findings.append(_finding("error", "kindle_process_missing", "Kindle client is not running", "No magicpad-kindle process was found", "Start the Kindle client from KUAL or the authorized deployment script."))
    flap = _flap_finding(sessions)
    if flap:
        findings.append(flap)
    findings.extend(_gesture_findings(sessions))
    findings.extend(_comparison_findings(sessions))
    order = {"error": 0, "warn": 1, "info": 2}
    findings.sort(key=lambda item: (order.get(item["severity"], 9), item["code"]))
    return findings


_IPV4 = re.compile(r"(?<![0-9A-Fa-f])(?:\d{1,3}\.){3}\d{1,3}(?![0-9A-Fa-f])")
_IPV6 = re.compile(r"(?<![0-9A-Fa-f:])(?:[0-9A-Fa-f]{0,4}:){2,7}[0-9A-Fa-f]{0,4}(?![0-9A-Fa-f:])")


def redact_ips(value: Any) -> Any:
    """Redact non-allowlisted IP addresses recursively in report values."""
    if isinstance(value, dict):
        return {key: redact_ips(item) for key, item in value.items()}
    if isinstance(value, list):
        return [redact_ips(item) for item in value]
    if not isinstance(value, str):
        return value

    def ipv4(match: re.Match[str]) -> str:
        address = match.group(0)
        octets = address.split(".")
        if address.startswith("192.168.15.") or address == "127.0.0.1":
            return address
        return "<lan-ip>"

    def ipv6(match: re.Match[str]) -> str:
        address = match.group(0)
        try:
            parsed = ipaddress.ip_address(address)
        except ValueError:
            return address
        if parsed == ipaddress.ip_address("::1"):
            return address
        return "<lan-ip>"

    return _IPV6.sub(ipv6, _IPV4.sub(ipv4, value))


def _redact_home_paths(value: Any) -> Any:
    if isinstance(value, dict):
        return {key: _redact_home_paths(item) for key, item in value.items()}
    if isinstance(value, list):
        return [_redact_home_paths(item) for item in value]
    if not isinstance(value, str):
        return value
    home = str(pathlib.Path.home())
    if home and home != "/":
        value = value.replace(home, "~")
    return value


def _sanitize_report(value: Any) -> Any:
    return _redact_home_paths(redact_ips(value))


def _run(command: list[str], timeout: float = 10.0, stdin_text: str | None = None) -> tuple[int, str, str]:
    try:
        completed = subprocess.run(command, input=stdin_text, capture_output=True, text=True, timeout=timeout, check=False)
        return completed.returncode, completed.stdout, completed.stderr
    except (OSError, subprocess.TimeoutExpired) as exc:
        return 1, "", str(exc)


def _endpoint_has_port(endpoint: str, port: int) -> bool:
    port_str = str(int(port))
    return endpoint.endswith(f".{port_str}") or endpoint.endswith(f":{port_str}")


def _parse_netstat_output(out: str, port: int) -> dict[str, Any]:
    listener = False
    peers: list[str] = []
    for line in out.splitlines():
        parts = line.split()
        if len(parts) < 6 or not parts[0].lower().startswith("tcp"):
            continue
        local, peer, state = parts[3], parts[4], parts[5].upper()
        if not _endpoint_has_port(local, port):
            continue
        if state == "LISTEN":
            listener = True
        elif state == "ESTABLISHED":
            peers.append(peer)
    transport: str | None = None
    selected_peer: str | None = None
    if peers:
        usb_peers = [p for p in peers if re.search(r"192\.168\.15\.", p)]
        if usb_peers:
            transport = "USB"
            selected_peer = usb_peers[0]
        else:
            transport = "WIFI"
            selected_peer = peers[0]
    return {
        "listener": listener,
        "connection_transport": transport,
        "peer": selected_peer,
        "established_count": len(peers),
    }


def _parse_ifconfig_usb_up(out: str) -> bool:
    blocks = re.split(r"(?m)^(?=[A-Za-z0-9_.-]+:\s)", out)
    for block in blocks:
        if re.search(r"\binet\s+192\.168\.15\.\d+\b", block) and re.search(r"\bstatus:\s*active\b", block, re.IGNORECASE):
            return True
    return False


def _unit_to_mb(value: float, unit: str) -> float:
    u = unit.upper()
    if u == "G":
        return value * 1024.0
    if u == "K":
        return value / 1024.0
    return value


def _parse_swapusage(out: str) -> dict[str, float]:
    result: dict[str, float] = {}
    total = re.search(r"total\s*=\s*([0-9.]+)\s*([KMG])", out, re.IGNORECASE)
    used = re.search(r"used\s*=\s*([0-9.]+)\s*([KMG])", out, re.IGNORECASE)
    if total and used:
        total_mb = _unit_to_mb(float(total.group(1)), total.group(2))
        used_mb = _unit_to_mb(float(used.group(1)), used.group(2))
        result["swap_total_mb"] = total_mb
        result["swap_used_mb"] = used_mb
        if total_mb > 0:
            result["swap_used_pct"] = used_mb / total_mb * 100.0
    return result


def _probe_mac(port: int) -> tuple[dict[str, Any], list[str]]:
    state: dict[str, Any] = {
        "process_count": None,
        "processes": [],
        "ps_ok": False,
        "listener": None,
        "connection_transport": None,
        "peer": None,
        "established_count": 0,
        "usb_interface_up": False,
    }
    errors: list[str] = []
    rc, out, err = _run(["ps", "-axo", "pid=,etime=,%cpu=,rss=,command="])
    if rc == 0:
        state["ps_ok"] = True
        state["process_count"] = 0
        for line in out.splitlines():
            if "MagicPad.app/Contents/MacOS/MagicPad" not in line:
                continue
            parts = line.strip().split(None, 4)
            state["process_count"] += 1
            if len(parts) >= 4:
                state["processes"].append({
                    "pid": _int(parts[0], 0),
                    "etime": parts[1],
                    "cpu_pct": _float(parts[2], 0.0),
                    "rss_kb": _int(parts[3], 0),
                })
    else:
        errors.append(f"ps probe failed: {err.strip() or 'unknown error'}")
    rc, out, err = _run(["netstat", "-an", "-p", "tcp"])
    if rc == 0:
        state.update(_parse_netstat_output(out, port))
    else:
        errors.append(f"netstat probe failed: {err.strip() or 'unknown error'}")
    rc, out, err = _run(["ifconfig"])
    if rc == 0:
        state["usb_interface_up"] = _parse_ifconfig_usb_up(out)
    else:
        errors.append(f"ifconfig probe failed: {err.strip() or 'unknown error'}")
    rc, out, err = _run(["sysctl", "-n", "vm.swapusage"])
    if rc == 0:
        state.update(_parse_swapusage(out))
    rc, out, err = _run(["sysctl", "-n", "hw.ncpu"])
    if rc == 0:
        state["cpu_count"] = _int(out.strip(), 0)
    try:
        state["loadavg"] = list(os.getloadavg())
    except OSError as exc:
        errors.append(f"load average probe failed: {exc}")
    return state, errors


def _parse_kindle_probe_output(out: str) -> tuple[dict[str, Any] | None, str | None]:
    if "---MAGICPAD_DOCTOR---" not in out or "---MAGICPAD_LOG---" not in out:
        return None, "Kindle SSH probe returned incomplete output"
    _, rest = out.split("---MAGICPAD_DOCTOR---", 1)
    before, log_part = rest.split("---MAGICPAD_LOG---", 1)
    log_text = log_part.split("---MAGICPAD_END---", 1)[0]
    state: dict[str, Any] = {"running": False, "log_text": log_text}
    for line in before.splitlines():
        if "=" not in line or line.startswith("---"):
            continue
        key, value = line.split("=", 1)
        value = value.strip()
        if key == "pid":
            pid = _int(value, 0)
            state["running"] = pid > 0
            state["pid"] = pid
        elif key == "vmrss_line":
            match = re.search(r"VmRSS:\s*(\d+)", value)
            if match:
                state["vmrss_kb"] = int(match.group(1))
        elif key == "proc_stat":
            # /proc/<pid>/stat format: pid (comm) state ppid ... field 14=utime, 15=stime
            rparen = value.rfind(")")
            if rparen != -1:
                fields = value[rparen + 1:].split()
                # After ')': fields[0] is state (field 3), so utime (field 14) is fields[11], stime (field 15) is fields[12]
                if len(fields) >= 13:
                    state["cpu_time"] = str(_int(fields[11], 0) + _int(fields[12], 0))
        elif key == "battery_capacity":
            if value:
                state["battery_capacity"] = max(0, min(100, _int(value, 0)))
        elif key in {"vmrss_kb", "fb_rotate", "charger_online", "usb_carrier"}:
            if value:
                state[key] = _int(value, 0)
        elif key in {"battery_status", "usb_operstate", "cpu_time"}:
            state[key] = value
    return state, None


def _probe_kindle(ip: str, timeout: float) -> tuple[dict[str, Any] | None, str | None]:
    # BusyBox-safe probe: avoids pgrep and awk entirely; uses /tmp/magicpad.pid + kill -0,
    # falling back to POSIX ps + grep, and parses /proc/<pid>/status & stat in Python.
    remote = r'''printf '%s\n' '---MAGICPAD_DOCTOR---';
pid='';
if [ -r /tmp/magicpad.pid ]; then
  read cand < /tmp/magicpad.pid 2>/dev/null || cand='';
  if [ -n "$cand" ] && kill -0 "$cand" 2>/dev/null; then
    pid="$cand";
  fi;
fi;
if [ -z "$pid" ]; then
  line=$(ps | grep '[m]agicpad-kindle' | head -n 1);
  if [ -n "$line" ]; then
    set -- $line;
    pid="$1";
  fi;
fi;
printf 'pid=%s\n' "$pid";
if [ -n "$pid" ]; then
  printf 'vmrss_line='; grep '^VmRSS:' "/proc/$pid/status" 2>/dev/null | head -n 1 || true; printf '\n';
  printf 'proc_stat='; cat "/proc/$pid/stat" 2>/dev/null || true; printf '\n';
fi;
printf 'fb_rotate='; cat /sys/class/graphics/fb0/rotate 2>/dev/null || true; printf '\n';
printf 'battery_capacity='; cat /sys/class/power_supply/max77796-battery/capacity 2>/dev/null || true; printf '\n';
printf 'battery_status='; cat /sys/class/power_supply/max77796-battery/status 2>/dev/null || true; printf '\n';
printf 'charger_online='; cat /sys/class/power_supply/max77796-charger/online 2>/dev/null || true; printf '\n';
printf 'usb_carrier='; cat /sys/class/net/usb0/carrier 2>/dev/null || true; printf '\n';
printf 'usb_operstate='; cat /sys/class/net/usb0/operstate 2>/dev/null || true; printf '\n';
printf '%s\n' '---MAGICPAD_LOG---'; cat /tmp/magicpad.log 2>/dev/null || true;
printf '\n%s\n' '---MAGICPAD_END---';'''
    command = ["ssh", "-o", "BatchMode=yes", "-o", f"ConnectTimeout={max(1, int(timeout))}", f"root@{ip}", "sh", "-s"]
    rc, out, err = _run(command, timeout=max(10.0, timeout + 5.0), stdin_text=remote)
    if rc != 0:
        return None, f"Kindle SSH probe failed: {err.strip() or 'ssh exited with status ' + str(rc)}"
    return _parse_kindle_probe_output(out)


def _print_text(report: dict[str, Any]) -> None:
    print(f"MagicPad doctor: {report['status']}")
    mac = report.get("mac")
    if isinstance(mac, dict):
        proc = mac.get("process_count")
        transport = mac.get("connection_transport") or "NONE"
        listener = "LISTEN" if mac.get("listener") else ("NO-LISTEN" if mac.get("listener") is False else "UNKNOWN")
        swap_part = ""
        if mac.get("swap_used_mb") is not None and mac.get("swap_used_pct") is not None:
            swap_part = f", swap={mac['swap_used_mb']:.0f}MB ({mac['swap_used_pct']:.1f}%)"
        print(f"  Mac: procs={proc}, {listener}, link={transport}, usb_if={'up' if mac.get('usb_interface_up') else 'down'}{swap_part}")
    kindle = report.get("kindle")
    if isinstance(kindle, dict):
        pid = kindle.get("pid") or 0
        rss = kindle.get("vmrss_kb")
        rss_part = f"{rss}kB" if rss is not None else "?"
        bat = kindle.get("battery_capacity")
        bat_status = kindle.get("battery_status") or "?"
        bat_part = f"{bat}% ({bat_status})" if bat is not None else bat_status
        print(f"  Kindle: pid={pid}, rss={rss_part}, bat={bat_part}, fb_rotate={kindle.get('fb_rotate', '?')}, usb_carrier={kindle.get('usb_carrier', '?')}")
    sessions = report.get("sessions") or []
    if sessions:
        latest = sessions[-1]
        stats_list = latest.get("stats") or []
        if stats_list:
            st = stats_list[-1]
            ev = st.get("events") or {}
            dg = st.get("diag") or {}
            click_l = ev.get("click_l", 0)
            untap_1f = dg.get("untap_1f", 0)
            denom = click_l + untap_1f
            miss_str = f"{untap_1f}/{denom} ({untap_1f / denom:.1%})" if denom else "0/0"
            print(
                f"  Touch (latest session): frames={st.get('frames', 0)}, hz={st.get('hz', 0):.1f}, "
                f"click_l={click_l}, click_r={ev.get('click_r', 0)}, untap_1f={miss_str}, "
                f"tap_avg={st.get('tap_avg_ms', 0):.0f}ms (max {st.get('tap_max_ms', 0):.0f}ms), "
                f"travel_max={st.get('travel_max_px', 0):.1f}px"
            )
    for finding in report.get("findings", []):
        print(f"[{finding['severity'].upper()}] {finding['title']} ({finding['code']})")
        print(f"  Evidence: {finding['evidence']}")
        print(f"  Recommendation: {finding['recommendation']}")
    if report.get("errors"):
        for error in report["errors"]:
            print(f"[ERROR] {error}")


def _build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="Read-only MagicPad health diagnostics")
    parser.add_argument("--kindle-ip", default=os.environ.get("KINDLE_IP", "192.168.15.244"))
    parser.add_argument("--port", type=int, default=8765)
    parser.add_argument("--log-file", help="parse a local lifecycle log without live probes")
    parser.add_argument("--json", action="store_true", help="emit a structured JSON report")
    parser.add_argument("--quiet-ok", action="store_true", help="emit nothing when healthy")
    parser.add_argument("--ssh-timeout", type=float, default=5.0)
    return parser


def main(argv: list[str] | None = None) -> int:
    args = _build_parser().parse_args(argv)
    errors: list[str] = []
    mac_state: dict[str, Any] | None = None
    kindle_state: dict[str, Any] | None = None
    if args.log_file:
        requested_path = pathlib.Path(args.log_file).expanduser()
        token_path = pathlib.Path.home() / ".config" / "magicpad" / "token"
        try:
            if requested_path.resolve() == token_path.resolve():
                raise PermissionError("refusing to read the MagicPad token path")
            with requested_path.open("r", encoding="utf-8", errors="replace") as handle:
                log_text = handle.read()
        except OSError as exc:
            report = _sanitize_report({"status": "error", "findings": [], "errors": [f"Unable to read log file: {exc}"]})
            if args.json:
                print(json.dumps(report, sort_keys=True))
            else:
                _print_text(report)
            return 2
    else:
        mac_state, mac_errors = _probe_mac(args.port)
        errors.extend(mac_errors)
        kindle_state, kindle_error = _probe_kindle(args.kindle_ip, args.ssh_timeout)
        if kindle_error:
            errors.append(kindle_error)
            log_text = ""
        else:
            log_text = str(kindle_state.get("log_text", ""))
    sessions = parse_log_text(log_text)
    findings = analyze(sessions, mac_state=mac_state, kindle_state=kindle_state)
    if not sessions and not errors:
        findings.append(_finding("warn", "no_parsed_sessions", "No valid lifecycle records found in log", "Log contained 0 recognizable MagicPad lifecycle sessions", "Verify that Kindle lifecycle logging is enabled and /tmp/magicpad.log is non-empty."))
    if errors:
        findings.append(_finding("error", "operational_probe_failure", "Live diagnostic probe failed", "; ".join(errors), "Resolve the reported probe failure and run the doctor again."))
    findings.sort(key=lambda item: ({"error": 0, "warn": 1, "info": 2}.get(item["severity"], 9), item["code"]))
    status = "error" if any(item["severity"] == "error" for item in findings) else "warn" if any(item["severity"] == "warn" for item in findings) else "healthy"
    report = {
        "status": status,
        "findings": findings,
        "sessions": [session.to_dict() for session in sessions],
        "mac": mac_state,
        "kindle": ({key: value for key, value in (kindle_state or {}).items() if key != "log_text"} if kindle_state else None),
        "errors": errors,
    }
    report = _sanitize_report(report)
    exit_code = 1 if any(item["severity"] in {"error", "warn"} for item in findings) else 0
    if errors:
        exit_code = 2
    if args.quiet_ok and status == "healthy":
        return 0
    if args.json:
        print(json.dumps(report, indent=2, sort_keys=True))
    else:
        _print_text(report)
    return exit_code


if __name__ == "__main__":
    raise SystemExit(main())
