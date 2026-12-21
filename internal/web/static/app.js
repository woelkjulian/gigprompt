// Phone UI: remote control, set editing with drag and drop, song library
// with PDF upload, singers.
(() => {
  "use strict";

  const $ = (sel, root = document) => root.querySelector(sel);

  const prefs = {
    get(key, fallback) {
      try {
        const v = localStorage.getItem("app." + key);
        return v === null ? fallback : JSON.parse(v);
      } catch {
        return fallback;
      }
    },
    set(key, value) {
      try {
        localStorage.setItem("app." + key, JSON.stringify(value));
      } catch {}
    },
  };

  const state = {
    tab: prefs.get("tab", "show"),
    editId: prefs.get("editProgram", 0), // program shown in the Sets tab
    display: null,
    programs: [],
    activeId: 0,
    program: null, // edited in the Sets tab
    live: null, // on the display
    songs: [],
    singers: [],
    query: "",
    tag: "",
    selected: new Set(),
    dragging: false,
    stale: false,
  };

  // ---- helpers ----------------------------------------------------------

  function h(tag, props, ...kids) {
    const el = document.createElement(tag);
    for (const [k, v] of Object.entries(props || {})) {
      if (v === undefined || v === null || v === false) continue;
      if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
      else if (k === "class") el.className = v;
      else if (k === "dataset") Object.assign(el.dataset, v);
      else if (k === "style") Object.assign(el.style, v);
      else if (k in el && typeof v !== "string") el[k] = v;
      else if (k === "value" || k === "checked") el[k] = v;
      else el.setAttribute(k, v === true ? "" : v);
    }
    for (const kid of kids.flat()) {
      if (kid === null || kid === undefined || kid === false) continue;
      el.append(kid instanceof Node ? kid : String(kid));
    }
    return el;
  }

  async function api(method, path, body) {
    const res = await fetch(path, {
      method,
      headers: body ? { "Content-Type": "application/json" } : {},
      body: body ? JSON.stringify(body) : undefined,
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(data.error || `${res.status} ${res.statusText}`);
    return data;
  }

  let toastTimer;
  function toast(msg, isErr) {
    const el = $("#toast");
    el.textContent = msg;
    el.className = "toast" + (isErr ? " err" : "");
    el.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => (el.hidden = true), isErr ? 6000 : 2500);
  }

  // run wraps a user action: errors become a toast.
  function run(fn) {
    return (...args) => Promise.resolve().then(() => fn(...args)).catch((e) => toast(e.message, true));
  }

  function songById(id) {
    return state.songs.find((s) => s.id === id);
  }

  function setsOf(program) {
    return program ? program.sets : [];
  }

  // ---- data -------------------------------------------------------------

  let loading = false;
  let reload = false;
  async function load() {
    if (loading) {
      reload = true;
      return;
    }
    loading = true;
    try {
      do {
        reload = false;
        const [display, programs, songs, singers] = await Promise.all([
          api("GET", "/api/display"),
          api("GET", "/api/programs"),
          api("GET", "/api/songs"),
          api("GET", "/api/singers"),
        ]);
        Object.assign(state, { display, programs: programs.programs, activeId: programs.activeId, songs, singers });
        if (!state.programs.some((p) => p.id === state.editId)) {
          state.editId = state.activeId || (state.programs[0] && state.programs[0].id) || 0;
        }
        state.program = state.editId ? await api("GET", `/api/programs/${state.editId}`) : null;
        state.live = state.activeId === state.editId ? state.program
          : state.activeId ? await api("GET", `/api/programs/${state.activeId}`) : null;
        for (const id of state.selected) if (!songById(id)) state.selected.delete(id);
      } while (reload);
      render();
    } catch (e) {
      toast(e.message, true);
    } finally {
      loading = false;
    }
  }

  function render() {
    const live = state.programs.find((p) => p.id === state.activeId);
    $("#title").textContent = live ? live.name : "GigPrompt";
    renderShow();
    if (state.dragging) state.stale = true;
    else renderProgram();
    renderLibrary();
    renderMore();
  }

  function connect() {
    const es = new EventSource("/events?role=control");
    es.addEventListener("change", load);
    es.onopen = () => $("#conn").classList.remove("off");
    es.onerror = () => $("#conn").classList.add("off");
  }

  // ---- tabs -------------------------------------------------------------

  function showTab(tab) {
    state.tab = tab;
    prefs.set("tab", tab);
    for (const b of document.querySelectorAll(".tabs button")) b.classList.toggle("active", b.dataset.tab === tab);
    for (const s of document.querySelectorAll(".tab")) s.hidden = s.id !== "tab-" + tab;
    window.scrollTo(0, 0);
  }

  // ---- show (remote) ------------------------------------------------------

  const act = run((action) => api("POST", "/api/display/action", { action }));
  const font = run((delta) => api("POST", "/api/display/font", { delta }));

  function renderShow() {
    const d = state.display;
    const root = $("#tab-show");
    root.replaceChildren();
    if (!d) return;

    const pageInfo = d.pages > 1 && d.page >= 0 ? ` · page ${d.page + 1}/${d.pages}` : "";
    root.append(
      h("div", { class: "card now" },
        h("div", { class: "set" }, d.setName ? `${d.setName} · ${d.setPos}/${d.setSize}${pageInfo}` : "—"),
        h("div", { class: "song" }, d.song ? d.song.title : "Nothing selected"),
        h("div", { class: "next" }, d.next ? `Next: ${d.next}` : d.index >= 0 && d.index === d.total - 1 ? "Last song" : ""),
        !d.boxConnected && h("div", { class: "small", style: { color: "var(--danger)", marginTop: "6px" } },
          "Stage screen not connected. Pages are counted on a tablet showing the lyrics, if there is one; otherwise Next jumps by song."),
      ),
      h("div", { class: "pad" },
        h("button", { onclick: () => act("prev"), "aria-label": "Back" }, "◀"),
        h("button", { class: "next-btn", onclick: () => act("next") }, "Next ▶"),
      ),
      h("div", { class: "pad2" },
        h("button", { onclick: () => act("song_start") }, "⏮ Song start"),
        h("button", { onclick: () => act("next_song") }, "Next song ⏭"),
      ),
      h("div", { class: "font" },
        h("button", { onclick: () => font(-0.1), "aria-label": "Smaller text" }, "A−"),
        h("span", { class: "val" }, Math.round(d.globalFontScale * 100) + "%"),
        h("button", { onclick: () => font(0.1), "aria-label": "Larger text" }, "A+"),
      ),
      h("div", { class: "segmented", role: "group", "aria-label": "Screen colours" },
        [["dark", "● Dark stage"], ["light", "○ Daylight"]].map(([theme, label]) =>
          h("button", {
            class: d.theme === theme ? "on" : "",
            "aria-pressed": String(d.theme === theme),
            onclick: run(() => api("POST", "/api/display/theme", { theme })),
          }, label))),
    );

    if (state.programs.length > 1) {
      root.append(
        h("label", {}, "Live program"),
        h("select", { onchange: run((e) => activate(Number(e.target.value), e.target)) },
          state.programs.map((p) => h("option", { value: p.id, selected: p.id === state.activeId }, p.name))),
      );
    }

    const live = state.live;
    if (live) {
      root.append(h("h2", {}, "Running order — tap to jump"));
      let n = 0;
      for (const set of live.sets) {
        root.append(h("div", { class: "muted small", style: { margin: "10px 0 6px" } }, set.name));
        root.append(h("ul", { class: "list" },
          set.items.map((it) => {
            n++;
            return h("li", {
              class: "tap" + (it.id === d.itemId ? " current" : ""),
              onclick: run(() => api("POST", "/api/display/goto", { itemId: it.id })),
            }, h("span", { class: "num" }, n), h("span", { class: "t" }, it.title));
          })));
      }
    } else if (!state.programs.length) {
      root.append(h("p", { class: "empty" }, "No program yet. Create one under Sets."));
    }

    root.append(h("p", {}, h("a", { class: "btn", href: "/display" }, "Show lyrics on this device")));
  }

  async function activate(id, select) {
    const name = (state.programs.find((p) => p.id === id) || {}).name;
    if (!confirm(`Switch the display to "${name}"? It starts at its first song.`)) {
      if (select) select.value = state.activeId;
      return;
    }
    await api("POST", `/api/programs/${id}/activate`);
    state.editId = id;
    prefs.set("editProgram", id);
  }

  // ---- program (sets) ----------------------------------------------------

  function renderProgram() {
    const root = $("#tab-program");
    root.replaceChildren();

    const head = h("div", { class: "row" },
      state.programs.length
        ? h("select", {
            class: "grow",
            onchange: (e) => {
              state.editId = Number(e.target.value);
              prefs.set("editProgram", state.editId);
              load();
            },
          }, state.programs.map((p) => h("option", { value: p.id, selected: p.id === state.editId },
            p.name + (p.id === state.activeId ? " (live)" : ""))))
        : h("span", { class: "grow muted" }, "No programs yet"),
      h("button", { class: "icon", onclick: newProgram, "aria-label": "New program" }, "＋"),
      state.program && h("button", { class: "icon", onclick: programMenu, "aria-label": "Program options" }, "⋯"),
    );
    root.append(head);

    const p = state.program;
    if (!p) {
      root.append(h("p", { class: "empty" }, "A program is one gig or structure, with any number of sets.", h("br"),
        h("button", { class: "primary", onclick: newProgram, style: { marginTop: "12px" } }, "Create program")));
      return;
    }

    if (p.id !== state.activeId) {
      root.append(h("div", { class: "card row", style: { marginTop: "10px" } },
        h("span", { class: "grow muted" }, "Not on the display."),
        h("button", { onclick: run(() => activate(p.id)) }, "Make live")));
    }

    const sets = h("div", { style: { marginTop: "12px" } });
    let n = 0;
    for (const set of p.sets) {
      const items = h("ul", { class: "list set-items", dataset: { setId: set.id } },
        set.items.map((it) => {
          n++;
          return h("li", { dataset: { id: it.id }, class: it.id === state.display.itemId && p.id === state.activeId ? "current" : "" },
            h("span", { class: "handle", "aria-label": "Drag" }, "≡"),
            h("span", { class: "num" }, n),
            h("span", { class: "t" }, it.title),
            h("button", {
              class: "icon ghost", "aria-label": "Remove from set",
              onclick: run(() => api("DELETE", `/api/items/${it.id}`)),
            }, "✕"));
        }));
      sets.append(h("div", { class: "set-block", dataset: { setId: set.id } },
        h("div", { class: "set-head" },
          h("span", { class: "handle set-handle", "aria-label": "Drag set" }, "⇅"),
          h("span", { class: "name" }, set.name, h("span", { class: "tag" }, set.items.length)),
          h("button", { onclick: () => openPicker(set) }, "＋ Songs"),
          h("button", { class: "icon ghost", onclick: () => setMenu(set), "aria-label": "Set options" }, "⋯")),
        items));
      sortableItems(items);
    }
    root.append(sets);
    Sortable.create(sets, {
      handle: ".set-handle",
      animation: 150,
      onStart: () => (state.dragging = true),
      onEnd: run(async (e) => {
        dragEnded();
        if (e.oldIndex !== e.newIndex) await api("POST", `/api/sets/${e.item.dataset.setId}/move`, { index: e.newIndex });
      }),
    });

    root.append(h("button", {
      style: { width: "100%" },
      onclick: run(async () => {
        const name = prompt("Name of the new set", `Set ${p.sets.length + 1}`);
        if (name) await api("POST", `/api/programs/${p.id}/sets`, { name });
      }),
    }, "＋ Add set"));
  }

  function sortableItems(list) {
    Sortable.create(list, {
      group: "items",
      handle: ".handle",
      animation: 150,
      onStart: () => (state.dragging = true),
      onEnd: run(async (e) => {
        dragEnded();
        if (e.from === e.to && e.oldIndex === e.newIndex) return;
        await api("POST", `/api/items/${e.item.dataset.id}/move`, { setId: Number(e.to.dataset.setId), index: e.newIndex });
      }),
    });
  }

  function dragEnded() {
    state.dragging = false;
    if (state.stale) {
      state.stale = false;
      renderProgram();
    }
  }

  function newProgram() {
    const name = h("input", { type: "text", value: "Gig", "aria-label": "Name" });
    const sets = h("input", { type: "text", inputmode: "numeric", value: "4", "aria-label": "Number of sets" });
    openSheet("New program", [
      h("label", {}, "Name"), name,
      h("label", {}, "Number of sets"), sets,
      h("p", { class: "row" }, h("span", { class: "grow" }),
        h("button", {
          class: "primary",
          onclick: run(async () => {
            const p = await api("POST", "/api/programs", { name: name.value, sets: Number(sets.value) || 0 });
            state.editId = p.id;
            prefs.set("editProgram", p.id);
            closeSheet();
            load();
          }),
        }, "Create")),
    ]);
    name.select();
  }

  function programMenu() {
    const p = state.program;
    actionSheet(p.name, [
      { label: "Rename", fn: async () => {
          const name = prompt("Program name", p.name);
          if (name) await api("PATCH", `/api/programs/${p.id}`, { name });
        } },
      p.id !== state.activeId && { label: "Make live", fn: () => activate(p.id) },
      { label: "Delete program", danger: true, fn: async () => {
          if (confirm(`Delete "${p.name}" with all its sets? The songs stay in the library.`)) {
            await api("DELETE", `/api/programs/${p.id}`);
          }
        } },
    ]);
  }

  function setMenu(set) {
    actionSheet(set.name, [
      { label: "Rename", fn: async () => {
          const name = prompt("Set name", set.name);
          if (name) await api("PATCH", `/api/sets/${set.id}`, { name });
        } },
      { label: "Upload PDFs into this set", fn: () => pickFiles(set.id) },
      { label: "Delete set", danger: true, fn: async () => {
          if (confirm(`Delete "${set.name}"? The songs stay in the library.`)) await api("DELETE", `/api/sets/${set.id}`);
        } },
    ]);
  }

  function openPicker(set) {
    const chosen = [];
    const inSet = new Set(set.items.map((it) => it.songId));
    const search = h("input", { type: "search", placeholder: "Search songs", "aria-label": "Search songs" });
    const list = h("ul", { class: "list" });
    const addBtn = h("button", { class: "primary", disabled: true }, "Add");

    function draw() {
      const q = search.value.trim().toLowerCase();
      list.replaceChildren(...state.songs
        .filter((s) => !q || s.title.toLowerCase().includes(q))
        .map((s) => {
          const box = h("input", { type: "checkbox", class: "check", checked: chosen.includes(s.id), tabindex: -1 });
          return h("li", {
            class: "tap",
            onclick: () => {
              const i = chosen.indexOf(s.id);
              if (i >= 0) chosen.splice(i, 1);
              else chosen.push(s.id);
              box.checked = i < 0;
              addBtn.disabled = !chosen.length;
              addBtn.textContent = chosen.length ? `Add ${chosen.length}` : "Add";
            },
          }, box, h("span", { class: "t" }, s.title), inSet.has(s.id) && h("span", { class: "tag" }, "in set"));
        }));
      if (!state.songs.length) list.append(h("li", { class: "muted" }, "No songs yet — upload PDFs first."));
    }
    search.addEventListener("input", draw);
    addBtn.addEventListener("click", run(async () => {
      // Chosen order is tap order, so tapping songs in running order works.
      await api("POST", `/api/sets/${set.id}/items`, { songIds: chosen });
      closeSheet();
      toast(`Added ${chosen.length} to ${set.name}`);
    }));
    draw();
    openSheet(`Add to ${set.name}`, [
      search,
      h("p", { class: "small muted" }, "Tap songs in the order they should play."),
      list,
      h("div", { class: "row", style: { position: "sticky", bottom: "0", background: "var(--bg)", padding: "10px 0" } },
        h("button", { onclick: () => pickFiles(set.id) }, "Upload PDFs"),
        h("span", { class: "grow" }), addBtn),
    ]);
  }

  // ---- library --------------------------------------------------------

  let libraryBuilt = false;
  let fileInput;

  function buildLibrary() {
    const root = $("#tab-library");
    fileInput = h("input", { type: "file", accept: "application/pdf,.pdf", multiple: true, hidden: true });
    fileInput.addEventListener("change", () => {
      upload([...fileInput.files], fileInput.dataset.setId);
      fileInput.value = "";
    });
    const search = h("input", { type: "search", placeholder: "Search title, tag or lyrics", "aria-label": "Search" });
    search.addEventListener("input", () => {
      state.query = search.value;
      drawSongs();
    });
    root.append(
      fileInput,
      h("div", { class: "row" },
        h("button", { class: "primary grow", onclick: () => pickFiles() }, "⬆ Upload PDFs"),
        h("button", { onclick: () => openEditor(null) }, "＋ Type in")),
      h("div", { id: "upload-progress", class: "progress", hidden: true }, h("div")),
      h("div", { style: { marginTop: "12px" } }, search),
      h("div", { id: "chips", class: "chips" }),
      h("ul", { id: "songs", class: "list" }),
      h("div", { id: "actionbar", class: "actionbar", hidden: true }),
    );
    libraryBuilt = true;
  }

  function renderLibrary() {
    if (!libraryBuilt) buildLibrary();
    const tags = [...new Set(state.songs.flatMap((s) => s.tags))].sort((a, b) => a.localeCompare(b));
    if (state.tag && !tags.includes(state.tag)) state.tag = "";
    $("#chips").replaceChildren(
      ...(tags.length ? ["", ...tags] : []).map((t) =>
        h("button", {
          class: state.tag === t ? "on" : "",
          onclick: () => {
            state.tag = t;
            renderLibrary();
          },
        }, t || "All")),
    );
    drawSongs();
  }

  function drawSongs() {
    const q = state.query.trim().toLowerCase();
    const songs = state.songs.filter((s) =>
      (!state.tag || s.tags.includes(state.tag)) &&
      (!q || s.title.toLowerCase().includes(q) || s.tags.some((t) => t.toLowerCase().includes(q)) || s.body.toLowerCase().includes(q)));
    const list = $("#songs");
    list.replaceChildren(...songs.map((s) =>
      h("li", { class: "tap", onclick: (e) => e.target.type !== "checkbox" && openEditor(s) },
        h("input", {
          type: "checkbox", class: "check", "aria-label": "Select " + s.title, checked: state.selected.has(s.id),
          onchange: (e) => {
            if (e.target.checked) state.selected.add(s.id);
            else state.selected.delete(s.id);
            drawActionbar();
          },
        }),
        h("span", { class: "t" }, s.title),
        s.showPdf && h("span", { class: "tag" }, "PDF"),
        s.tags.slice(0, 3).map((t) => h("span", { class: "tag" }, t)))));
    if (!songs.length) {
      list.append(h("li", { class: "muted" }, state.songs.length ? "No matching songs." : "No songs yet. Upload lyric PDFs — several at once is fine."));
    }
    drawActionbar();
  }

  function drawActionbar() {
    const bar = $("#actionbar");
    const n = state.selected.size;
    bar.hidden = n === 0;
    if (!n) return;
    bar.replaceChildren(
      h("span", { class: "grow" }, `${n} selected`),
      h("button", { class: "primary", onclick: chooseSetForSelected }, "Add to set"),
      h("button", { class: "danger", onclick: run(deleteSelected) }, "Delete"),
      h("button", { class: "icon ghost", "aria-label": "Clear selection", onclick: () => {
        state.selected.clear();
        drawSongs();
      } }, "✕"),
    );
  }

  function chooseSetForSelected() {
    // Keep the library's order (alphabetical) for the added songs.
    const ids = state.songs.filter((s) => state.selected.has(s.id)).map((s) => s.id);
    const sets = setsOf(state.program);
    if (!sets.length) {
      toast("Create a program with sets first (Sets tab).", true);
      return;
    }
    actionSheet(`Add ${ids.length} songs to…`, sets.map((set) => ({
      label: `${state.program.name} › ${set.name}`,
      fn: async () => {
        await api("POST", `/api/sets/${set.id}/items`, { songIds: ids });
        state.selected.clear();
        toast(`Added ${ids.length} to ${set.name}`);
      },
    })));
  }

  async function deleteSelected() {
    const ids = [...state.selected];
    if (!confirm(`Delete ${ids.length} songs? They are also removed from all sets.`)) return;
    for (const id of ids) await api("DELETE", `/api/songs/${id}`);
    state.selected.clear();
    toast(`Deleted ${ids.length} songs`);
  }

  function pickFiles(setId) {
    if (!libraryBuilt) buildLibrary();
    if (setId) fileInput.dataset.setId = setId;
    else delete fileInput.dataset.setId;
    fileInput.click();
  }

  function upload(files, setId) {
    if (!files.length) return;
    closeSheet();
    const form = new FormData();
    for (const f of files) form.append("files", f);
    if (setId) form.append("setId", setId);
    const bar = $("#upload-progress");
    bar.hidden = false;
    bar.firstChild.style.width = "0";
    toast(`Uploading ${files.length} file${files.length > 1 ? "s" : ""}…`);

    const xhr = new XMLHttpRequest();
    xhr.open("POST", "/api/songs/upload");
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable) bar.firstChild.style.width = Math.round((e.loaded / e.total) * 90) + "%";
    };
    xhr.onloadend = () => {
      bar.hidden = true;
      let res = {};
      try {
        res = JSON.parse(xhr.responseText);
      } catch {}
      if (xhr.status !== 200) {
        toast(res.error || `Upload failed (${xhr.status || "no connection"})`, true);
        return;
      }
      const lines = [`Imported ${res.songs.length} of ${files.length}.`];
      const asPdf = res.songs.filter((s) => s.showPdf).length;
      if (asPdf) lines.push(`${asPdf} without readable text — shown as PDF.`);
      for (const e of res.errors) lines.push(`${e.file || "Set"}: ${e.error}`);
      toast(lines.join("\n"), res.errors.length > 0);
    };
    xhr.send(form);
  }

  function openEditor(song) {
    const isNew = !song;
    song = song || { title: "", body: "", tags: [], showPdf: false, pdfPages: 0, fontScale: null };
    const title = h("input", { type: "text", value: song.title, "aria-label": "Title" });
    const tags = h("input", { type: "text", value: song.tags.join(", "), placeholder: "e.g. Anna, ballad", "aria-label": "Tags" });
    const body = h("textarea", { value: song.body, spellcheck: false, "aria-label": "Lyrics" });
    const showPdf = h("input", { type: "checkbox", class: "check", checked: song.showPdf });
    const pct = Math.round((song.fontScale || 1) * 100);
    const sizeLabel = h("span", {}, pct + "%");
    const size = h("input", { type: "range", min: 50, max: 200, step: 5, value: pct, "aria-label": "Text size for this song" });
    size.addEventListener("input", () => (sizeLabel.textContent = size.value + "%"));

    function insertMarker(name) {
      const pos = body.selectionStart;
      const before = body.value.slice(0, pos);
      const text = (before && !before.endsWith("\n") ? "\n" : "") + "@" + name + "\n";
      body.setRangeText(text, pos, body.selectionEnd, "end");
      body.focus();
    }

    const save = run(async () => {
      const scale = Number(size.value) / 100;
      const payload = {
        title: title.value,
        body: body.value,
        tags: tags.value.split(",").map((t) => t.trim()).filter(Boolean),
        showPdf: showPdf.checked,
        fontScale: scale === 1 ? null : scale,
      };
      if (isNew) await api("POST", "/api/songs", payload);
      else await api("PUT", `/api/songs/${song.id}`, payload);
      closeSheet();
      toast("Saved");
    });

    openSheet(isNew ? "New song" : "Edit song", [
      h("label", {}, "Title"), title,
      h("label", {}, "Tags (comma separated)"), tags,
      h("label", {}, "Lyrics"),
      h("div", { class: "markers" },
        state.singers.map((s) => h("button", {
          style: { borderColor: s.color, color: s.color }, onclick: () => insertMarker(s.name),
        }, "@" + s.name)),
        h("button", { onclick: () => insertMarker("all") }, "@all")),
      body,
      h("p", { class: "small muted" },
        "A line with only “@Name” colours the following lines in that singer’s colour, “@Anna+Ben” for duets, “@all” back to normal. Empty lines separate verses and are kept together on one page where possible."),
      song.pdfPages > 0 && h("label", { class: "row", style: { color: "var(--fg)" } },
        showPdf, h("span", { class: "grow" }, "Show original PDF instead of text"),
        h("a", { href: `/api/songs/${song.id}/pdf`, target: "_blank", class: "btn" }, "Open PDF")),
      h("label", { class: "row" }, h("span", { class: "grow" }, "Text size for this song"), sizeLabel),
      h("div", { class: "row" }, size, h("button", { onclick: () => {
        size.value = 100;
        sizeLabel.textContent = "100%";
      } }, "Reset")),
      h("div", { class: "row", style: { marginTop: "20px" } },
        !isNew && h("button", {
          class: "danger",
          onclick: run(async () => {
            if (!confirm(`Delete "${song.title}"? It is also removed from all sets.`)) return;
            await api("DELETE", `/api/songs/${song.id}`);
            closeSheet();
          }),
        }, "Delete"),
        h("span", { class: "grow" }),
        h("button", { class: "primary", onclick: save }, "Save")),
    ]);
  }

  // ---- more: singers, links ----------------------------------------------

  let moreBuilt = false;

  function buildMore() {
    const root = $("#tab-more");
    const name = h("input", { type: "text", placeholder: "Name, e.g. Anna", "aria-label": "Singer name", class: "grow" });
    const color = h("input", { type: "color", value: "#4fc3f7", class: "swatch", "aria-label": "Colour" });
    root.append(
      h("h2", {}, "Singers"),
      h("p", { class: "small muted" }, "Each singer gets a colour. In the lyrics, a line “@Name” switches to that colour."),
      h("ul", { id: "singers", class: "list" }),
      h("div", { class: "row" }, color, name,
        h("button", {
          onclick: run(async () => {
            await api("POST", "/api/singers", { name: name.value.trim(), color: color.value });
            name.value = "";
          }),
        }, "Add")),
      h("h2", {}, "Display"),
      h("p", {}, h("a", { class: "btn", href: "/display" }, "Show lyrics on this device")),
      h("p", { class: "small muted" }, "Tablets follow the stage screen and can set their own text size. Tap the lyrics for options; ⏯ shows stage controls in case the footswitch fails."),
      h("h2", {}, "System"),
      h("p", {}, h("a", { class: "btn", href: "/status" }, "Status, diagnostics & backup")),
    );
    moreBuilt = true;
  }

  function renderMore() {
    if (!moreBuilt) buildMore();
    $("#singers").replaceChildren(...state.singers.map((s) =>
      h("li", {},
        h("input", {
          type: "color", class: "swatch", value: s.color, "aria-label": `Colour of ${s.name}`,
          onchange: run((e) => api("POST", "/api/singers", { name: s.name, color: e.target.value })),
        }),
        h("span", { class: "t", style: { color: s.color, fontWeight: 600 } }, s.name),
        h("button", {
          class: "icon ghost", "aria-label": `Delete ${s.name}`,
          onclick: run(async () => {
            if (confirm(`Delete singer ${s.name}? Their lines are shown in the default colour.`)) {
              await api("DELETE", `/api/singers/${s.id}`);
            }
          }),
        }, "✕"))));
    if (!state.singers.length) $("#singers").append(h("li", { class: "muted" }, "No singers yet."));
  }

  // ---- sheets -------------------------------------------------------------

  function openSheet(title, content) {
    const sheet = $("#sheet");
    $(".sheet-body", sheet).replaceChildren(
      h("div", { class: "sheet-head" }, h("h3", {}, title),
        h("button", { class: "icon ghost", onclick: closeSheet, "aria-label": "Close" }, "✕")),
      ...content);
    sheet.hidden = false;
  }

  function closeSheet() {
    $("#sheet").hidden = true;
  }

  function actionSheet(title, items) {
    openSheet(title, items.filter(Boolean).map((it) =>
      h("button", {
        class: it.danger ? "danger" : "",
        style: { width: "100%", marginBottom: "8px", justifyContent: "flex-start" },
        onclick: run(async () => {
          closeSheet();
          await it.fn();
        }),
      }, it.label)));
  }

  // ---- start --------------------------------------------------------------

  $("#sheet").addEventListener("click", (e) => {
    if (e.target.id === "sheet") closeSheet();
  });
  for (const b of document.querySelectorAll(".tabs button")) b.addEventListener("click", () => showTab(b.dataset.tab));
  showTab(state.tab);
  connect();
})();
