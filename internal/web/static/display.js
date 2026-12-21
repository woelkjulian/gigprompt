// Display page. With ?role=box it is the screen in the monitor box: it lays
// out the current song, reports pages back to the server and is driven by
// the footswitch. Without it, it mirrors the box on a tablet ("following")
// or browses on its own ("free"), each with its own font size.
(() => {
  "use strict";

  const isBox = new URLSearchParams(location.search).get("role") === "box";
  if (!isBox) document.body.classList.add("tablet");

  const $ = (id) => document.getElementById(id);
  const flow = $("flow");
  const viewport = $("viewport");

  const prefs = {
    get(key, fallback) {
      try {
        const v = localStorage.getItem("display." + key);
        return v === null ? fallback : JSON.parse(v);
      } catch {
        return fallback;
      }
    },
    set(key, value) {
      try {
        localStorage.setItem("display." + key, JSON.stringify(value));
      } catch {}
    },
  };

  let view = null; // last /api/display response
  let rendered = null; // {key, pdf, pages, anchors, page, step, total, song}
  let localScale = isBox ? 1 : prefs.get("scale", 1);
  let me = isBox ? "" : prefs.get("me", "");
  let free = null; // {order, index, song} while browsing independently
  let lastReport = "";

  async function api(method, path, body) {
    const res = await fetch(path, {
      method,
      headers: body ? { "Content-Type": "application/json" } : {},
      body: body ? JSON.stringify(body) : undefined,
    });
    if (!res.ok) throw new Error(`${method} ${path}: ${res.status}`);
    return res.json();
  }

  // ---- layout ---------------------------------------------------------

  function size() {
    return { w: viewport.clientWidth, h: viewport.clientHeight };
  }

  function contentKey(song, singers, scale) {
    const { w, h } = size();
    return JSON.stringify([song && song.id, song && song.updatedAt, song && song.showPdf, scale, w, h, me, singers]);
  }

  function lineStyle(el, line, colors) {
    const known = (line.singers || []).map((n) => colors[n.toLowerCase()]).filter(Boolean);
    if (known.length === 1) {
      el.style.color = known[0];
    } else if (known.length > 1) {
      el.classList.add("duet");
      el.style.backgroundImage = `linear-gradient(90deg, ${known.join(", ")})`;
    }
    if (me && line.singers && line.singers.length &&
        !line.singers.some((n) => n.toLowerCase() === me.toLowerCase())) {
      el.classList.add("dim");
    }
  }

  async function render(song, singers, scale) {
    const key = contentKey(song, singers, scale);
    if (rendered && rendered.key === key) return false;

    const { w, h } = size();
    flow.innerHTML = "";
    flow.className = "";
    flow.style.transform = "";
    flow.style.setProperty("--scale", scale);
    $("empty").hidden = !!song;
    rendered = { key, pdf: false, pages: 1, anchors: [0], page: 0, step: h, total: h, song };
    if (!song) return true;

    if (song.showPdf) {
      flow.className = "pdf";
      flow.style.width = "";
      flow.style.columnWidth = "";
      const imgs = [];
      for (let n = 1; n <= song.pdfPages; n++) {
        const img = new Image();
        img.src = `/api/songs/${song.id}/pages/${n}`;
        img.style.width = Math.round(w * Math.min(scale, 1)) + "px";
        img.alt = `${song.title} page ${n}`;
        flow.appendChild(img);
        imgs.push(img.decode().catch(() => {}));
      }
      await Promise.all(imgs);
      const total = flow.scrollHeight;
      // Overlap pages a little so no line is lost at the cut.
      const step = Math.max(1, Math.floor(h * 0.9));
      const pages = total <= h ? 1 : Math.ceil((total - h) / step) + 1;
      Object.assign(rendered, { pdf: true, pages, anchors: [], step, total });
      return true;
    }

    const colors = {};
    for (const s of singers) colors[s.name.toLowerCase()] = s.color;
    flow.style.width = w + "px";
    flow.style.columnWidth = w + "px";
    let stanza = null;
    song.lines.forEach((line, idx) => {
      if (!line.text.trim()) {
        stanza = null;
        return;
      }
      if (!stanza) {
        stanza = document.createElement("div");
        stanza.className = "stanza";
        flow.appendChild(stanza);
      }
      const el = document.createElement("div");
      el.className = "line";
      el.dataset.idx = idx;
      el.textContent = line.text;
      lineStyle(el, line, colors);
      stanza.appendChild(el);
    });

    const pages = Math.max(1, Math.round(flow.scrollWidth / w));
    const anchors = new Array(pages).fill(-1);
    for (const el of flow.querySelectorAll(".line")) {
      const col = Math.min(pages - 1, Math.floor((el.offsetLeft + 1) / w));
      if (anchors[col] === -1) anchors[col] = Number(el.dataset.idx);
    }
    for (let i = 0; i < pages; i++) {
      if (anchors[i] === -1) anchors[i] = i > 0 ? anchors[i - 1] : 0;
    }
    Object.assign(rendered, { pages, anchors });
    return true;
  }

  function pageForLine(line) {
    if (!rendered || rendered.pdf) return 0;
    let page = 0;
    rendered.anchors.forEach((a, i) => {
      if (a <= line) page = i;
    });
    return page;
  }

  function clampPage(page) {
    if (page === -1) return rendered.pages - 1;
    return Math.max(0, Math.min(page, rendered.pages - 1));
  }

  function show(page) {
    rendered.page = page;
    if (rendered.pdf) {
      const { h } = size();
      const y = Math.min(page * rendered.step, Math.max(0, rendered.total - h));
      flow.style.transform = `translateY(${-y}px)`;
    } else {
      flow.style.transform = `translateX(${-page * size().w}px)`;
    }
  }

  // ---- header / footer ------------------------------------------------

  function header(info) {
    $("h-set").textContent = info.setName ? `${info.setName} · ${info.setPos}/${info.setSize}` : "";
    $("h-title").textContent = rendered && rendered.song ? rendered.song.title : info.programName || "";
    $("h-page").textContent = rendered && rendered.pages > 1 ? `${rendered.page + 1}/${rendered.pages}` : "";
    let next = "";
    if (info.next) next = `Next: ${info.next}`;
    else if (info.index >= 0 && info.index === info.total - 1) next = "Last song";
    $("f-next").textContent = next;
  }

  function status(text, offline) {
    const el = $("f-status");
    el.textContent = text;
    el.classList.toggle("offline", !!offline);
  }

  // ---- box and follow mode -------------------------------------------

  async function apply(v) {
    const prev = view;
    view = v;
    document.body.classList.toggle("light", v.theme === "light");
    if (free) {
      fillSingers(v.singers);
      return;
    }
    const scale = v.fontScale * localScale;
    const before = rendered && !rendered.pdf ? rendered.anchors[rendered.page] : null;
    const sameItem = prev && prev.itemId === v.itemId;
    await render(v.song, v.singers, scale);

    // The stage screen leads the page layout; without it, this tablet does.
    const leading = isBox || !v.boxConnected;
    let page;
    if (!leading) {
      page = v.song && !v.song.showPdf && v.anchorLine >= 0 ? pageForLine(v.anchorLine) : clampPage(v.page);
    } else if (sameItem && prev.page === v.page && before !== null) {
      // Same position, new layout (font size, edit, resize): stay on the
      // page that holds the line that was at the top.
      page = pageForLine(before);
    } else {
      page = clampPage(v.page);
    }
    show(page);
    header(v);
    fillSingers(v.singers);
    if (leading) report(v);
  }

  function report(v) {
    if (!v.itemId || !rendered) return;
    const msg = { itemId: v.itemId, pages: rendered.pages, page: rendered.page, anchors: rendered.anchors };
    const key = JSON.stringify(msg);
    const inSync = v.page === rendered.page && v.pages === rendered.pages;
    if (inSync && key === lastReport) return;
    // Tablets with different text sizes disagree on the page count; each
    // reports a layout once, so they can't keep overriding each other.
    if (!isBox && key === lastReport) return;
    msg.role = isBox ? "box" : "follower";
    lastReport = key;
    api("POST", "/api/display/layout", msg).catch((e) => console.error(e));
  }

  // Refreshes are serialised; changes arriving meanwhile coalesce into one
  // more run.
  let running = false;
  let again = false;
  async function refresh() {
    if (running) {
      again = true;
      return;
    }
    running = true;
    try {
      do {
        again = false;
        await apply(await api("GET", "/api/display"));
      } while (again);
    } catch (e) {
      console.error(e);
    } finally {
      running = false;
    }
  }

  function connect() {
    const es = new EventSource(`/events?role=${isBox ? "box" : "follower"}`);
    es.addEventListener("change", refresh);
    es.onopen = () => status(free ? "Free" : "");
    es.onerror = () => status("Reconnecting…", true);
  }

  // ---- tablet: free mode, toolbar -------------------------------------

  async function enterFree() {
    if (!view || !view.programId) return;
    const program = await api("GET", `/api/programs/${view.programId}`);
    const order = [];
    for (const set of program.sets) {
      set.items.forEach((it, i) => order.push({ ...it, setName: set.name, setPos: i + 1, setSize: set.items.length }));
    }
    free = { order, index: Math.max(0, order.findIndex((it) => it.id === view.itemId)) };
    $("mode-btn").textContent = "Free";
    $("mode-btn").classList.add("free");
    status("Free");
    freeHeader();
  }

  function leaveFree() {
    free = null;
    $("mode-btn").textContent = "Following";
    $("mode-btn").classList.remove("free");
    status("");
    rendered = null;
    refresh();
  }

  function freeHeader() {
    const it = free.order[free.index];
    const next = free.order[free.index + 1];
    header({
      setName: it && it.setName, setPos: it && it.setPos, setSize: it && it.setSize,
      next: next && next.title, index: free.index, total: free.order.length,
    });
  }

  async function freeGo(index, page) {
    const it = free.order[index];
    if (!it) return;
    const song = await api("GET", `/api/songs/${it.songId}/view`);
    free.index = index;
    await render(song, view.singers, view.globalFontScale * (song.fontScale || 1) * localScale);
    show(clampPage(page));
    freeHeader();
  }

  function freeStep(dir) {
    if (!rendered) return;
    const page = rendered.page + dir;
    if (page >= 0 && page < rendered.pages) {
      show(page);
      freeHeader();
    } else if (dir > 0) {
      freeGo(free.index + 1, 0);
    } else {
      freeGo(free.index - 1, -1);
    }
  }

  function rescale(factor) {
    localScale = Math.round(Math.min(3, Math.max(0.4, localScale * factor)) * 100) / 100;
    prefs.set("scale", localScale);
    if (free) {
      freeGo(free.index, rendered ? rendered.page : 0);
    } else {
      refresh();
    }
  }

  function fillSingers(singers) {
    const sel = $("me");
    const want = ["", ...singers.map((s) => s.name)].join("\n");
    if (sel.dataset.names === want) return;
    sel.dataset.names = want;
    sel.length = 1;
    for (const s of singers) sel.add(new Option(s.name, s.name, false, s.name === me));
  }

  function setupTablet() {
    const toolbar = $("toolbar");
    $("stage").addEventListener("click", (e) => {
      const x = e.clientX / window.innerWidth;
      if (free && x < 0.3) freeStep(-1);
      else if (free && x > 0.7) freeStep(1);
      else toolbar.hidden = !toolbar.hidden;
    });
    toolbar.addEventListener("click", (e) => {
      const act = e.target.dataset.act;
      if (act === "font+") rescale(1.1);
      if (act === "font-") rescale(1 / 1.1);
      if (act === "mode") Promise.resolve(free ? leaveFree() : enterFree()).catch((err) => console.error(err));
    });
    $("me").addEventListener("change", (e) => {
      me = e.target.value;
      prefs.set("me", me);
      rescale(1);
    });
    setupRemote();
  }

  // Stage controls on the phone: a backup for a dead footswitch. They always
  // drive the box screen, also in free mode.
  function setupRemote() {
    const toggle = $("remote-toggle");
    const panel = $("remote");
    const showRemote = (on) => {
      panel.hidden = !on;
      toggle.setAttribute("aria-pressed", String(on));
      toggle.setAttribute("aria-label", on ? "Hide stage controls" : "Show stage controls");
      document.body.classList.toggle("remote-on", on);
      prefs.set("remote", on);
    };
    toggle.hidden = false;
    showRemote(prefs.get("remote", false));
    toggle.addEventListener("click", () => {
      showRemote(panel.hidden);
      // The viewport height changed; lay out again.
      window.dispatchEvent(new Event("resize"));
    });
    panel.addEventListener("click", (e) => {
      const action = e.target.closest("button")?.dataset.action;
      if (!action) return;
      if (navigator.vibrate) navigator.vibrate(15);
      api("POST", "/api/display/action", { action }).catch(() => status("Not sent — no connection", true));
    });
  }

  // ---- box: keyboard as footswitch fallback ---------------------------

  function setupBoxKeys() {
    const keys = {
      ArrowRight: "next", PageDown: "next", " ": "next",
      ArrowLeft: "prev", PageUp: "prev",
      ArrowDown: "next_song", ArrowUp: "song_start",
    };
    document.addEventListener("keydown", (e) => {
      if (e.repeat) return;
      if (keys[e.key]) {
        e.preventDefault();
        api("POST", "/api/display/action", { action: keys[e.key] }).catch((err) => console.error(err));
      } else if (e.key === "+" || e.key === "-") {
        api("POST", "/api/display/font", { delta: e.key === "+" ? 0.1 : -0.1 }).catch((err) => console.error(err));
      }
    });
  }

  let resizeTimer;
  window.addEventListener("resize", () => {
    clearTimeout(resizeTimer);
    resizeTimer = setTimeout(() => (free ? freeGo(free.index, rendered.page) : refresh()), 200);
  });

  if (isBox) setupBoxKeys();
  else setupTablet();
  connect();
})();
