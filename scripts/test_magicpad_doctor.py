import importlib.util
import json
import os
import pathlib
import subprocess
import tempfile
import unittest


ROOT = pathlib.Path(__file__).resolve().parent.parent
MODULE_PATH = ROOT / "scripts" / "magicpad-doctor.py"
spec = importlib.util.spec_from_file_location("magicpad_doctor", MODULE_PATH)
doctor = importlib.util.module_from_spec(spec)
import sys
sys.modules[spec.name] = doctor
spec.loader.exec_module(doctor)


NEW_STATS = (
    "frames=120 hz=49.0 dt_avg_ms=20.4 dt_max_ms=42.0 "
    "events=move:100,click_l:15,click_r:2,click_m:0,scroll:4,pinch:0,swipe:0,drag:0,shortcut:0 "
    "untapped=20 taps=20 tap_avg_ms=100.0 tap_max_ms=330.0 travel_avg_px=4.0 travel_max_px=17.6 "
    "diag=spike_drop:1,syn_drop:2,shield_break:0,drag_lock:0,drag_lock_to:1,rclick_rebase:0,pre2f_drop:0,scroll_rejoin:0,hold_select:3,untap_1f:5,untap_2f:11,untap_3f:0"
)
OLD_STATS = (
    "frames=100 hz=60.0 dt_avg_ms=16.6 dt_max_ms=30.0 scroll_h:3 "
    "events=move:80,click_l:20,click_r:12,scroll:2 "
    "untapped=1 taps=20 tap_avg_ms=80.0 tap_max_ms=200.0 travel_avg_px=3.0 travel_max_px=8.0 "
    "diag=spike_drop:0,syn_drop:0,untap_1f:0"
)


class DoctorTests(unittest.TestCase):
    def test_parse_compacted_partial_multiple_sessions_old_new_and_malformed(self):
        text = """2027-01-01T00:00:00Z event=stats frames=80 hz=55.0 events=move:1,click_l:2\ncorrupt line\n2027-01-01T01:00:00Z event=start rotate=90\n2027-01-01T01:00:01Z event=link state=up transport=USB\n2027-01-01T01:00:02Z event=stats {old}\n2027-01-01T01:00:03Z event=stop reason=signal\n2027-01-01T02:00:00Z event=start rotate=0\n2027-01-01T02:00:01Z event=stats {new}\n2027-01-01T02:00:02Z event=stats malformed=1\n""".format(old=OLD_STATS, new=NEW_STATS)
        sessions = doctor.parse_log_text(text)
        self.assertEqual(len(sessions), 3)
        self.assertTrue(sessions[0].partial)
        self.assertEqual(sessions[0].latest_stats.frames, 80)
        self.assertEqual(sessions[1].rotate, 90)
        self.assertEqual(sessions[1].latest_stats.events["click_l"], 20)
        self.assertEqual(sessions[2].rotate, 0)
        self.assertEqual(sessions[2].latest_stats.diag["untap_2f"], 11)
        self.assertEqual(sessions[2].latest_stats.diag["hold_select"], 3)

    def test_darkwake_flap_positive_and_touch_negative(self):
        def log(frames):
            return "\n".join([
                "2027-01-01T00:00:00Z event=start rotate=0",
                "2027-01-01T00:00:01Z event=link state=up transport=WIFI",
                f"2027-01-01T00:00:02Z event=stats frames={frames} hz=60",
                "2027-01-01T01:00:00Z event=power from=disconnected_standby to=active bat=90 ext=0 usb=0",
                "2027-01-01T02:00:00Z event=power from=disconnected_standby to=active bat=90 ext=0 usb=0",
                "2027-01-01T03:00:00Z event=power from=disconnected_standby to=active bat=90 ext=0 usb=0",
            ])
        sessions = doctor.parse_log_text(log(100))
        self.assertTrue(any(f["code"] == "darkwake_flap" for f in doctor.analyze(sessions)))
        touched = log(100).replace("2027-01-01T02:00:00Z event=power", "2027-01-01T01:30:00Z event=stats frames=101 hz=60\n2027-01-01T02:00:00Z event=power")
        sessions = doctor.parse_log_text(touched)
        self.assertFalse(any(f["code"] == "darkwake_flap" for f in doctor.analyze(sessions)))

    def test_touch_rules_and_previous_session_fallback(self):
        sessions = doctor.parse_log_text("2027-01-01T00:00:00Z event=start rotate=0\n2027-01-01T00:00:01Z event=stats " + NEW_STATS)
        codes = {f["code"] for f in doctor.analyze(sessions)}
        self.assertTrue({"low_frame_rate", "spike_drop", "syn_drop", "drag_lock_to", "single_finger_tap_miss_rate", "tap_travel_boundary", "tap_duration_boundary", "two_finger_untap_review"}.issubset(codes))

        previous = "2027-01-01T00:00:00Z event=start rotate=0\n2027-01-01T00:00:01Z event=stats " + OLD_STATS
        latest = "2027-01-01T01:00:00Z event=start rotate=0\n2027-01-01T01:00:01Z event=stats frames=10 hz=20"
        findings = doctor.analyze(doctor.parse_log_text(previous + "\n" + latest))
        codes = {f["code"] for f in findings}
        self.assertIn("session_recent_restart", codes)
        self.assertNotIn("low_frame_rate", codes)

    def test_guard_diagnostics_are_info_findings(self):
        stats = NEW_STATS.replace("pre2f_drop:0,scroll_rejoin:0", "pre2f_drop:2,scroll_rejoin:1")
        sessions = doctor.parse_log_text(
            "2027-01-01T00:00:00Z event=start rotate=0\n"
            "2027-01-01T00:00:01Z event=stats " + stats
        )
        findings = doctor.analyze(sessions)
        guarded = {f["code"]: f for f in findings if f["code"] in {"pre2f_drop", "scroll_rejoin"}}
        self.assertEqual(set(guarded), {"pre2f_drop", "scroll_rejoin"})
        self.assertTrue(all(item["severity"] == "info" for item in guarded.values()))

    def test_live_state_rules_and_redaction(self):
        findings = doctor.analyze([], {"process_count": 2, "usb_interface_up": True, "connection_transport": "WIFI", "swap_used_pct": 90, "swap_used_mb": 6000}, {"fb_rotate": 1, "rss_kb": 40000, "running": False})
        codes = {f["code"] for f in findings}
        self.assertIn("mac_process_duplicate", codes)
        self.assertIn("usb_stuck_on_wifi", codes)
        self.assertIn("kindle_rotation", codes)
        self.assertIn("kindle_memory", codes)
        self.assertIn("kindle_process_missing", codes)
        self.assertEqual(doctor.redact_ips("192.168.15.244 127.0.0.1 ::1 10.2.3.4 2001:db8::1"), "192.168.15.244 127.0.0.1 ::1 <lan-ip> <lan-ip>")

    def test_cli_log_file_json_quiet_and_exit_codes(self):
        healthy = "2027-01-01T00:00:00Z event=start rotate=0\n2027-01-01T00:00:01Z event=stats frames=100 hz=60 events=click_l:1 diag=untap_1f:0\n"
        warning = "2027-01-01T00:00:00Z event=start rotate=0\n2027-01-01T00:00:01Z event=stats frames=100 hz=40\n"
        with tempfile.TemporaryDirectory() as directory:
            healthy_path = pathlib.Path(directory) / "healthy.log"
            warning_path = pathlib.Path(directory) / "warning.log"
            healthy_path.write_text(healthy)
            warning_path.write_text(warning)
            script = str(MODULE_PATH)
            quiet = subprocess.run([script, "--log-file", str(healthy_path), "--quiet-ok"], text=True, capture_output=True)
            self.assertEqual(quiet.returncode, 0)
            self.assertEqual(quiet.stdout, "")
            report = subprocess.run([script, "--log-file", str(warning_path), "--json"], text=True, capture_output=True)
            self.assertEqual(report.returncode, 1)
            self.assertEqual(json.loads(report.stdout)["status"], "warn")
            info_log = pathlib.Path(directory) / "info.log"
            info_log.write_text("2027-01-01T00:00:00Z event=start rotate=0\n2027-01-01T00:00:01Z event=stats frames=100 hz=60 travel_max_px=18\n")
            info = subprocess.run([script, "--log-file", str(info_log), "--json"], text=True, capture_output=True)
            self.assertEqual(info.returncode, 0)
            self.assertEqual(json.loads(info.stdout)["status"], "healthy")
            missing = subprocess.run([script, "--log-file", str(pathlib.Path(directory) / "missing")], text=True, capture_output=True)
            self.assertEqual(missing.returncode, 2)

            ip_missing = subprocess.run([script, "--log-file", str(pathlib.Path(directory) / "10.2.3.4.log")], text=True, capture_output=True)
            self.assertEqual(ip_missing.returncode, 2)
            self.assertNotIn("10.2.3.4", ip_missing.stdout)
            self.assertIn("<lan-ip>", ip_missing.stdout)

            empty_path = pathlib.Path(directory) / "empty.log"
            empty_path.write_text("just garbage\n")
            empty_res = subprocess.run([script, "--log-file", str(empty_path), "--json"], text=True, capture_output=True)
            self.assertEqual(empty_res.returncode, 1)
            empty_json = json.loads(empty_res.stdout)
            self.assertEqual(empty_json["status"], "warn")
            self.assertTrue(any(f["code"] == "no_parsed_sessions" for f in empty_json["findings"]))

    def test_netstat_ifconfig_swap_and_kindle_parsers(self):
        netstat_out = "\n".join([
            "tcp4 0 0 10.0.0.5.54321 10.0.0.9.8765 ESTABLISHED",
            "tcp46 0 0 *.8765 *.* LISTEN",
            "tcp4 0 0 192.168.15.201.8765 192.168.15.244.51000 ESTABLISHED",
            "tcp4 0 0 10.0.0.5.8765 10.0.0.8.51001 ESTABLISHED",
        ])
        parsed_ns = doctor._parse_netstat_output(netstat_out, 8765)
        self.assertTrue(parsed_ns["listener"])
        self.assertEqual(parsed_ns["connection_transport"], "USB")
        self.assertEqual(parsed_ns["established_count"], 2)

        remote_only = "tcp4 0 0 10.0.0.5.54321 10.0.0.9.8765 ESTABLISHED\n"
        parsed_remote = doctor._parse_netstat_output(remote_only, 8765)
        self.assertFalse(parsed_remote["listener"])
        self.assertIsNone(parsed_remote["connection_transport"])

        mixed_if = "\n".join([
            "en0: flags=8863<UP>",
            "\tinet 10.0.0.5 netmask 0xffffff00",
            "\tstatus: active",
            "en7: flags=8863<UP>",
            "\tinet 192.168.15.201 netmask 0xffffff00",
            "\tstatus: inactive",
        ])
        self.assertFalse(doctor._parse_ifconfig_usb_up(mixed_if))
        active_usb = mixed_if.replace("status: inactive", "status: active")
        self.assertTrue(doctor._parse_ifconfig_usb_up(active_usb))

        swap_gb = doctor._parse_swapusage("total = 8.00G  used = 7.00G  free = 1.00G  (encrypted)")
        self.assertAlmostEqual(swap_gb["swap_total_mb"], 8192.0)
        self.assertAlmostEqual(swap_gb["swap_used_mb"], 7168.0)
        self.assertAlmostEqual(swap_gb["swap_used_pct"], 87.5)

        kindle_raw = "\n".join([
            "---MAGICPAD_DOCTOR---",
            "pid=28125",
            "vmrss_line=VmRSS:\t   10724 kB",
            "proc_stat=28125 (magicpad-kindle) S 1 28125 28125 0 -1 4194304 10 0 0 0 120 30 0 0 20 0 5 0 100",
            "fb_rotate=0",
            "battery_capacity=105",
            "battery_status=Full",
            "charger_online=0",
            "usb_carrier=1",
            "usb_operstate=up",
            "---MAGICPAD_LOG---",
            "2027-01-01T00:00:00Z event=start rotate=0",
            "---MAGICPAD_END---",
        ])
        k_state, k_err = doctor._parse_kindle_probe_output(kindle_raw)
        self.assertIsNone(k_err)
        self.assertTrue(k_state["running"])
        self.assertEqual(k_state["pid"], 28125)
        self.assertEqual(k_state["vmrss_kb"], 10724)
        self.assertEqual(k_state["cpu_time"], "150")
        self.assertEqual(k_state["battery_capacity"], 100)

    def test_darkwake_scoped_to_latest_session_and_fallback_zero_stats_and_ps_failure(self):
        # Historical session had 3 flaps, latest session is clean -> no darkwake_flap
        old_flap = "\n".join([
            "2027-01-01T00:00:00Z event=start rotate=0",
            "2027-01-01T00:00:01Z event=link state=up transport=WIFI",
            "2027-01-01T01:00:00Z event=power from=disconnected_standby to=active",
            "2027-01-01T02:00:00Z event=power from=disconnected_standby to=active",
            "2027-01-01T03:00:00Z event=power from=disconnected_standby to=active",
            "2027-01-01T04:00:00Z event=start rotate=0",
            "2027-01-01T04:00:01Z event=stats frames=100 hz=60",
        ])
        self.assertFalse(any(f["code"] == "darkwake_flap" for f in doctor.analyze(doctor.parse_log_text(old_flap))))

        # Latest session has zero stats -> fallback must still emit session_recent_restart
        zero_latest = "\n".join([
            "2027-01-01T00:00:00Z event=start rotate=0",
            "2027-01-01T00:00:01Z event=stats " + OLD_STATS,
            "2027-01-01T01:00:00Z event=start rotate=0",
        ])
        findings = doctor.analyze(doctor.parse_log_text(zero_latest))
        self.assertTrue(any(f["code"] == "session_recent_restart" for f in findings))

        # ps failure (process_count=None, ps_ok=False) must not emit mac_process_missing,
        # while listener=False when process is running emits mac_listener_missing.
        ps_fail = doctor.analyze([], {"process_count": None, "processes": [], "ps_ok": False, "listener": True})
        self.assertFalse(any(f["code"] == "mac_process_missing" for f in ps_fail))
        no_listen = doctor.analyze([], {"process_count": 1, "processes": [{"pid": 1}], "ps_ok": True, "listener": False})
        self.assertTrue(any(f["code"] == "mac_listener_missing" for f in no_listen))


if __name__ == "__main__":
    unittest.main()
