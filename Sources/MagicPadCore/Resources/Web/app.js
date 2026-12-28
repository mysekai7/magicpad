(() => {
  const $ = (id) => document.getElementById(id);
  const pad = $("pad");
  let token = localStorage.magicpadToken || "";
  let ws = null;
  let backoff = 500;
  let pingTimer = null;
  let reconnectTimer = null;
  let manualReconnectOnly = false;
  let landingUntil = 0;
  let down = new Map();
  let mode = "idle";
  let threeMode = "drag";
  let pendingDoubleTapDrag = false;
  let lastTapAt = 0;
  let lastTapPos = null;
  let multiStart = null;
  let previousCentroid = null;
  let initDist = 0;
  let lastDist = 0;
  let pinchRemainder = 0;
  let multiFingerCount = 0;
  let multiMaxTravel = 0;
  let lastMultiMoveAt = 0;
  let scrollPts = [];
  let wakeLock = null;

  const cfg = {
    sensitivity: +localStorage.sensitivity || 1.3,
    scrollSpeed: +localStorage.scrollSpeed || 1,
    natural: localStorage.natural !== "false",
    three: localStorage.three || "drag",
    dead: localStorage.dead !== undefined ? +localStorage.dead : 10,
    haptic: localStorage.haptic === "true",
    bar: localStorage.bar === "true"
  };

  const shortcuts = [
    ["⌘C", "c", ["cmd"]], ["⌘V", "v", ["cmd"]], ["⌘Z", "z", ["cmd"]],
    ["⌘A", "a", ["cmd"]], ["⌘W", "w", ["cmd"]], ["⌘Tab", "tab", ["cmd"]],
    ["Esc", "escape", []], ["Tab", "tab", []], ["⌫", "backspace", []],
    ["⏎", "enter", []], ["↑", "up", []], ["↓", "down", []],
    ["←", "left", []], ["→", "right", []], ["Mission Control", null, null],
    ["桌面←", "left", ["ctrl"]], ["桌面→", "right", ["ctrl"]]
  ];

  function save() {
    Object.entries(cfg).forEach(([key, value]) => { localStorage[key] = value; });
  }

  function send(message) {
    if (ws && ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ v: 1, ...message }));
  }

  function haptic() {
    if (cfg.haptic && navigator.vibrate) navigator.vibrate(8);
  }

  function clearWarning() {
    $("warningText").textContent = "";
    $("reclaim").hidden = true;
    $("warning").classList.remove("show");
  }

  function showWarning(text, reclaim = false) {
    $("warningText").textContent = text;
    $("reclaim").hidden = !reclaim;
    $("warning").classList.add("show");
  }

  function resetState() {
    down.clear();
    mode = "idle";
    pendingDoubleTapDrag = false;
    multiStart = null;
    previousCentroid = null;
    initDist = 0;
    lastDist = 0;
    pinchRemainder = 0;
    multiFingerCount = 0;
    multiMaxTravel = 0;
    scrollPts = [];
    send({ type: "cancel" });
  }

  function scheduleReconnect() {
    if (manualReconnectOnly || reconnectTimer) return;
    reconnectTimer = setTimeout(() => {
      reconnectTimer = null;
      connect();
    }, backoff);
    backoff = Math.min(5000, backoff * 2);
  }

  function syncSettings() {
    send({
      type: "settings",
      sensitivity: cfg.sensitivity,
      scrollSpeed: cfg.scrollSpeed,
      naturalScroll: cfg.natural
    });
  }

  function connect() {
    if (!token) {
      if (!$("pair").open) $("pair").showModal();
      return;
    }
    manualReconnectOnly = false;
    if (reconnectTimer) {
      clearTimeout(reconnectTimer);
      reconnectTimer = null;
    }
    if (pingTimer) {
      clearInterval(pingTimer);
      pingTimer = null;
    }
    const previous = ws;
    const socket = new WebSocket(`${location.protocol === "https:" ? "wss" : "ws"}://${location.host}/ws`);
    ws = socket;
    if (previous && previous.readyState < 2) previous.close();

    socket.onopen = () => {
      if (ws !== socket) return;
      backoff = 500;
      if (reconnectTimer) {
        clearTimeout(reconnectTimer);
        reconnectTimer = null;
      }
      send({ type: "auth", token });
      pingTimer = setInterval(() => send({ type: "ping", ts: performance.now() }), 3000);
      $("dot").style.color = "#4f4";
    };
    socket.onmessage = (event) => {
      if (ws !== socket) return;
      let message;
      try { message = JSON.parse(event.data); } catch { return; }
      if (message.type === "pong") $("rtt").textContent = `${Math.round(performance.now() - message.ts)}ms`;
      if (message.type === "authError") {
        manualReconnectOnly = true;
        showWarning("Token 无效，请重新配对");
        if (!$("pair").open) $("pair").showModal();
      }
      if (message.type === "authOk") {
        syncSettings();
        if (message.accessibilityGranted === true) clearWarning();
        else showWarning("请在 Mac 系统设置中允许终端使用辅助功能");
      }
      if (message.type === "status") {
        if (message.accessibilityGranted === true) clearWarning();
        else showWarning(message.message || "请在 Mac 系统设置中允许终端使用辅助功能");
      }
      if (message.type === "replaced") {
        manualReconnectOnly = true;
        showWarning("连接已被另一台设备接管", true);
      }
    };
    socket.onclose = () => {
      if (ws !== socket) return;
      clearInterval(pingTimer);
      pingTimer = null;
      resetState();
      $("dot").style.color = "#f44";
      scheduleReconnect();
    };
    socket.onerror = () => {
      if (ws !== socket) return;
      socket.close();
    };
  }

  function points() { return [...down.values()]; }

  function centroid() {
    const all = points();
    return {
      x: all.reduce((sum, point) => sum + point.x, 0) / all.length,
      y: all.reduce((sum, point) => sum + point.y, 0) / all.length
    };
  }

  function distance(a, b) { return Math.hypot(a.x - b.x, a.y - b.y); }

  function totalTravel() {
    return Math.max(...points().map((point) => Math.hypot(point.x - point.sx, point.y - point.sy)), 0);
  }

  function emitSwipe(dx, dy) {
    // Match macOS natural trackpad swipe direction:
    // swipe left (dx < 0) -> next/right Space; swipe right (dx > 0) -> previous/left Space.
    const name = Math.abs(dx) > Math.abs(dy)
      ? (dx < 0 ? "spaceRight" : "spaceLeft")
      : (dy < 0 ? "missionControl" : "appExpose");
    send({ type: "gesture", name });
    haptic();
    mode = "cooldown";
  }

  function endActiveGestureBeforeModeChange() {
    if (mode === "scroll") {
      send({ type: "scrollEnd", vx: 0, vy: 0 });
      scrollPts = [];
    } else if (mode === "drag" || mode === "threeDrag") {
      send({ type: "dragEnd" });
    } else if (mode === "threeSmart") {
      send({ type: "threeEnd" });
    }
  }

  function touchstart(event) {
    event.preventDefault();
    const wasEmpty = down.size === 0;
    let added = false;
    const now = performance.now();
    for (const touch of event.changedTouches) {
      if (touch.clientX < cfg.dead || touch.clientY < cfg.dead ||
          innerWidth - touch.clientX < cfg.dead || innerHeight - touch.clientY < cfg.dead) continue;
      down.set(touch.identifier, {
        x: touch.clientX, y: touch.clientY,
        sx: touch.clientX, sy: touch.clientY,
        t: now
      });
      added = true;
    }
    if (!added) return;
    if (wasEmpty) landingUntil = now + 40;
    if (mode === "cooldown") return;

    if (down.size === 1 && multiFingerCount === 0) {
      const point = points()[0];
      previousCentroid = { x: point.x, y: point.y };
      pendingDoubleTapDrag = !!lastTapPos && now - lastTapAt <= 260 && distance(point, lastTapPos) < 25;
      mode = pendingDoubleTapDrag ? "pendingDoubleTapDrag" : "one";
    } else if (down.size === 2) {
      endActiveGestureBeforeModeChange();
      const center = centroid();
      multiStart = center;
      previousCentroid = center;
      lastMultiMoveAt = now;
      multiFingerCount = Math.max(multiFingerCount, 2);
      multiMaxTravel = 0;
      initDist = distance(...points());
      lastDist = initDist;
      pinchRemainder = 0;
      mode = "maybeTwo";
    } else if (down.size >= 3) {
      endActiveGestureBeforeModeChange();
      const center = centroid();
      multiStart = center;
      previousCentroid = center;
      lastMultiMoveAt = now;
      multiFingerCount = Math.max(multiFingerCount, down.size);
      multiMaxTravel = 0;
      mode = down.size >= 4 ? "maybeSwipe" : (cfg.three === "drag" ? "maybeThreeDrag" : "maybeThreeSmart");
    }
    haptic();
  }

  function touchmove(event) {
    event.preventDefault();
    const now = performance.now();
    for (const touch of event.changedTouches) {
      const point = down.get(touch.identifier);
      if (!point) continue;
      point.x = touch.clientX;
      point.y = touch.clientY;
    }
    if (now < landingUntil || !down.size || mode === "cooldown") return;

    const count = down.size;
    const center = centroid();
    if (multiStart) multiMaxTravel = Math.max(multiMaxTravel, distance(center, multiStart));
    const lastCenter = previousCentroid || center;
    const dx = center.x - lastCenter.x;
    const dy = center.y - lastCenter.y;
    previousCentroid = center;

    if (count === 1) {
      if (multiFingerCount >= 2) return;
      const point = points()[0];
      const moveDX = point.x - point.sx;
      const moveDY = point.y - point.sy;
      if (pendingDoubleTapDrag && Math.hypot(moveDX, moveDY) > 6) {
        send({ type: "dragStart", button: "left" });
        mode = "drag";
        pendingDoubleTapDrag = false;
      }
      if (mode === "pendingDoubleTapDrag") return;
      const dt = Math.max(0.004, Math.min(0.1, (now - (point.lastMoveAt || point.t)) / 1000));
      point.lastMoveAt = now;
      if (mode === "drag") send({ type: "dragMove", dx, dy, dt });
      else send({ type: "move", dx, dy, dt });
      return;
    }

    if (count === 2 && multiStart) {
      const dist = distance(...points());
      const distChange = dist - initDist;
      const centroidTravel = distance(center, multiStart);
      if (mode === "maybeTwo" && Math.abs(distChange) > 24 && Math.abs(distChange) > centroidTravel) {
        mode = "pinch";
      }
      if (mode === "pinch") {
        pinchRemainder += dist - lastDist;
        lastDist = dist;
        const direction = pinchRemainder > 0 ? "out" : "in";
        while (Math.abs(pinchRemainder) >= 28) {
          send({ type: "pinch", direction });
          pinchRemainder -= Math.sign(pinchRemainder) * 28;
          haptic();
        }
        return;
      }
      if (mode === "maybeTwo" && centroidTravel > 6) {
        mode = "scroll";
        send({ type: "scrollStart" });
      }
      if (mode === "scroll") {
        scrollPts.push({ x: center.x, y: center.y, t: now });
        while (scrollPts.length > 1 && now - scrollPts[0].t > 80) scrollPts.shift();
        send({ type: "scrollMove", dx, dy });
      }
      return;
    }

    if (count >= 3 && multiStart) {
      const travel = distance(center, multiStart);
      if (count === 3 && cfg.three === "drag") {
        if (mode === "maybeThreeDrag" && travel > 4) {
          send({ type: "dragStart", button: "left" });
          mode = "threeDrag";
          lastMultiMoveAt = now;
        }
        if (mode === "threeDrag") {
          const dt = Math.max(0.004, Math.min(0.1, (now - lastMultiMoveAt) / 1000));
          lastMultiMoveAt = now;
          send({ type: "dragMove", dx, dy, dt });
        }
      } else if (count === 3 && cfg.three !== "drag") {
        if (mode === "maybeThreeSmart" && travel > 8) {
          send({ type: "threeStart" });
          mode = "threeSmart";
          const dt = Math.max(0.004, Math.min(0.1, (now - lastMultiMoveAt) / 1000));
          lastMultiMoveAt = now;
          send({ type: "threeMove", dx: center.x - multiStart.x, dy: center.y - multiStart.y, dt });
        } else if (mode === "threeSmart") {
          const dt = Math.max(0.004, Math.min(0.1, (now - lastMultiMoveAt) / 1000));
          lastMultiMoveAt = now;
          send({ type: "threeMove", dx, dy, dt });
        }
      } else if (mode === "maybeSwipe" && travel > 55) {
        emitSwipe(center.x - multiStart.x, center.y - multiStart.y);
      }
    }
  }

  function scrollVelocity(now) {
    if (scrollPts.length < 2) return { vx: 0, vy: 0 };
    const first = scrollPts[0];
    const last = scrollPts[scrollPts.length - 1];
    const dt = Math.max(0.004, (now - first.t) / 1000);
    return { vx: (last.x - first.x) / dt, vy: (last.y - first.y) / dt };
  }

  function touchend(event) {
    event.preventDefault();
    const countBefore = down.size;
    const now = performance.now();
    const beforePoints = points();
    const started = beforePoints[0]?.t || now;
    const elapsed = now - started;
    const travel = Math.max(...beforePoints.map((point) => Math.hypot(point.x - point.sx, point.y - point.sy)), 0);
    const gestureTravel = Math.max(travel, multiMaxTravel);
    const centerBefore = beforePoints.length ? centroid() : null;
    const gestureCount = multiFingerCount || (countBefore > 1 ? countBefore : 0);
    for (const touch of event.changedTouches) down.delete(touch.identifier);

    if (gestureCount >= 2) {
      if (mode === "threeDrag" && down.size < 3) {
        send({ type: "dragEnd" });
        mode = "cooldown";
      } else if (mode === "threeSmart" && down.size < 3) {
        send({ type: "threeEnd" });
        mode = "cooldown";
      } else if (mode === "scroll" && down.size < 2) {
        send({ type: "scrollEnd", ...scrollVelocity(now) });
        scrollPts = [];
        mode = "cooldown";
      } else if (mode === "pinch" && down.size < 2) {
        mode = "cooldown";
      } else if (down.size === 0 && mode === "maybeTwo" && elapsed < 240 && gestureTravel < 14) {
        send({ type: "click", button: "right", count: 1 });
      } else if (down.size === 0 && (mode === "maybeThreeDrag" || mode === "maybeThreeSmart" || mode === "maybeSwipe")) {
        if (gestureCount === 3 && elapsed < 240 && gestureTravel < 14) {
          send({ type: "click", button: "middle", count: 1 });
        } else if (gestureCount >= 4 && elapsed < 260 && gestureTravel < 18) {
          send({ type: "gesture", name: "showDesktop" });
          haptic();
        }
      }

      if (down.size === 0) {
        mode = "idle";
        multiStart = null;
        previousCentroid = null;
        pinchRemainder = 0;
        multiFingerCount = 0;
        multiMaxTravel = 0;
      }
      return;
    }

    const point = centerBefore || { x: 0, y: 0 };
    if (mode === "drag") {
      send({ type: "dragEnd" });
    } else if (elapsed < 220 && travel < 10) {
      send({ type: "click", button: "left", count: 1 });
      lastTapAt = now;
      lastTapPos = point;
    }
    pendingDoubleTapDrag = false;

    if (!down.size) {
      mode = "idle";
      multiStart = null;
      previousCentroid = null;
    }
  }

  ["touchstart", "touchmove", "touchend"].forEach((name) => {
    pad.addEventListener(name, name === "touchstart" ? touchstart : name === "touchmove" ? touchmove : touchend, { passive: false });
  });
  ["touchcancel", "contextmenu"].forEach((name) => {
    pad.addEventListener(name, (event) => { event.preventDefault(); resetState(); }, { passive: false });
  });
  ["gesturestart", "gesturechange", "gestureend"].forEach((name) => {
    pad.addEventListener(name, (event) => { event.preventDefault(); }, { passive: false });
  });
  ["visibilitychange", "blur", "orientationchange"].forEach((name) => {
    addEventListener(name, () => { if (document.hidden || name !== "visibilitychange") resetState(); });
  });

  $("keyboard").onclick = () => $("keyboardDrawer").classList.toggle("open");
  $("settings").onclick = () => $("settingsDrawer").classList.toggle("open");
  $("reconnect").onclick = () => { manualReconnectOnly = false; connect(); };
  $("reclaim").onclick = () => { manualReconnectOnly = false; clearWarning(); connect(); };
  $("stealth").onclick = () => document.body.classList.toggle("stealth");
  function submitText() {
    const value = $("textInput").value;
    if (!value) return;
    send({ type: "text", value });
    $("textInput").value = "";
    haptic();
  }
  $("sendText").onclick = submitText;
  $("textInput").addEventListener("keydown", (event) => {
    if (event.key === "Enter" && !event.isComposing) {
      event.preventDefault();
      submitText();
    }
  });

  const chips = $("chips");
  shortcuts.forEach(([label, key, modifiers]) => {
    const button = document.createElement("button");
    button.className = "chip";
    button.textContent = label;
    button.onclick = () => {
      if (label === "Mission Control") send({ type: "gesture", name: "missionControl" });
      else send({ type: "key", key, modifiers });
      haptic();
    };
    chips.appendChild(button);
  });

  [["sensitivity", "sensitivity"], ["scrollSpeed", "scrollSpeed"], ["dead", "dead"]].forEach(([id, key]) => {
    $(id).value = cfg[key];
    $(id).oninput = (event) => {
      cfg[key] = +event.target.value;
      save();
      syncSettings();
    };
  });
  $("natural").checked = cfg.natural;
  $("natural").onchange = (event) => { cfg.natural = event.target.checked; save(); syncSettings(); };
  $("three").value = cfg.three;
  $("three").onchange = (event) => { cfg.three = event.target.value; threeMode = cfg.three; save(); };
  $("haptic").checked = cfg.haptic;
  $("haptic").onchange = (event) => { cfg.haptic = event.target.checked; save(); };
  $("bottomBar").checked = cfg.bar;
  $("bottomBar").onchange = (event) => { cfg.bar = event.target.checked; save(); $("clickbar").classList.toggle("show", cfg.bar); };
  document.querySelectorAll("#clickbar button").forEach((button) => {
    button.onclick = () => { send({ type: "click", button: button.dataset.button, count: 1 }); haptic(); };
  });
  $("pairButton").onclick = () => {
    token = $("token").value.trim();
    if (token) {
      localStorage.magicpadToken = token;
      $("pair").close();
      manualReconnectOnly = false;
      connect();
    }
  };
  $("wake").onchange = async (event) => {
    if (!event.target.checked) {
      wakeLock?.release();
      wakeLock = null;
      $("wakeStatus").textContent = "";
      return;
    }
    if (!navigator.wakeLock) {
      $("wakeStatus").textContent = "此浏览器不支持 Wake Lock";
      return;
    }
    try {
      wakeLock = await navigator.wakeLock.request("screen");
      $("wakeStatus").textContent = "屏幕保持唤醒";
    } catch {
      $("wakeStatus").textContent = "需要 HTTPS 或 localhost 才能保持唤醒";
    }
  };

  if (location.hash.startsWith("#token=")) {
    try {
      token = decodeURIComponent(location.hash.slice(7));
      if (token) localStorage.magicpadToken = token;
    } catch {
      token = "";
    }
    history.replaceState(null, "", location.pathname);
  }
  $("clickbar").classList.toggle("show", cfg.bar);
  connect();
})();
