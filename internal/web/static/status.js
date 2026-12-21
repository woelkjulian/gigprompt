(() => {
  "use strict";

  const $ = (id) => document.getElementById(id);

  function el(tag, cls, text) {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined) e.textContent = text;
    return e;
  }

  let toastTimer;
  function toast(msg, isErr) {
    const t = $("toast");
    t.textContent = msg;
    t.className = "toast" + (isErr ? " err" : "");
    t.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => (t.hidden = true), isErr ? 8000 : 4000);
  }

  function since(iso) {
    const s = Math.floor((Date.now() - new Date(iso)) / 1000);
    if (s < 60) return `${s}s ago`;
    if (s < 3600) return `${Math.floor(s / 60)} min ago`;
    return `${Math.floor(s / 3600)} h ${Math.floor((s % 3600) / 60)} min ago`;
  }

  async function load() {
    try {
      const res = await fetch("/api/status");
      const s = await res.json();
      $("checks").replaceChildren(...s.checks.map((c) => {
        const li = el("li");
        const text = el("div", "t");
        text.style.whiteSpace = "normal";
        text.append(el("div", "name", c.name), el("div", "detail", c.detail));
        li.append(el("span", "dot " + c.state), text);
        return li;
      }));

      const rows = [
        ["Now showing", [s.display.program, s.display.set, s.display.song].filter(Boolean).join(" › ") || "—"],
        ["Page", s.display.pages > 1 ? `${s.display.page}/${s.display.pages}` : "—"],
        ["Phones", s.clients.control || 0],
        ["Tablets", s.clients.follower || 0],
        ["Last pedal", s.footswitch && s.footswitch.lastAction ? `${s.footswitch.lastAction} (${s.footswitch.lastKey}), ${since(s.footswitch.lastPress)}` : "—"],
        ["Version", s.version],
        ["Running since", since(s.startedAt)],
        ["Device", `${s.hostname} · ${s.model}`],
        ["Data", s.dataDir],
      ];
      $("details").replaceChildren(...rows.flatMap(([k, v]) => [el("dt", "", k), el("dd", "", String(v))]));
      $("updated").textContent = new Date().toLocaleTimeString();
    } catch (e) {
      $("updated").textContent = "offline";
    }
  }

  $("restore-btn").addEventListener("click", () => $("restore-file").click());
  $("restore-file").addEventListener("change", (e) => {
    const file = e.target.files[0];
    e.target.value = "";
    if (!file) return;
    if (!confirm(`Replace ALL songs, sets and settings with "${file.name}"?\nThe current state is saved on the device first.`)) return;
    const bar = $("restore-progress");
    bar.hidden = false;
    const form = new FormData();
    form.append("file", file);
    const xhr = new XMLHttpRequest();
    xhr.open("POST", "/api/restore");
    xhr.upload.onprogress = (ev) => {
      if (ev.lengthComputable) bar.firstChild.style.width = Math.round((ev.loaded / ev.total) * 95) + "%";
    };
    xhr.onloadend = () => {
      bar.hidden = true;
      let res = {};
      try {
        res = JSON.parse(xhr.responseText);
      } catch {}
      if (xhr.status === 200) {
        toast("Backup restored." + (res.configRestored ? " Footswitch settings take effect after a restart." : ""));
      } else {
        toast(res.error || `Restore failed (${xhr.status || "no connection"})`, true);
      }
      load();
    };
    xhr.send(form);
  });

  load();
  setInterval(load, 5000);
})();
