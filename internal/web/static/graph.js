// Spec graph page: draws /graph/data with cytoscape and the dagre layout as a
// tree of cards (spec, then its tasks through contains and part_of), with
// depends_on as dashed arrows from the dependency to the work waiting on it.
// Cards are coloured by status; a parent's card fills green with its leaf
// progress. Click focuses a card and its neighbours, double-click opens it.
(function () {
  "use strict";
  var $ = function (id) { return document.getElementById(id); };

  var copy = $("gcopy");
  if (copy) {
    copy.addEventListener("click", function () {
      var src = $(copy.dataset.for);
      if (!src || !navigator.clipboard) return;
      navigator.clipboard.writeText(src.textContent).then(function () {
        copy.textContent = "Copied";
        setTimeout(function () { copy.textContent = "Copy"; }, 1500);
      });
    });
  }

  var box = $("graph");
  if (!box || typeof cytoscape === "undefined") return;
  var info = $("ginfo"), stat = $("gstat"), find = $("gfind"), hideDone = $("gdone");
  var hasDagre = !!cytoscape("layout", "dagre");
  var dark = window.matchMedia ? window.matchMedia("(prefers-color-scheme: dark)") : null;
  var dir = "LR";
  var CARD_W = 232, SPEC_W = 264, LINE_H = 14, PAD = 16;

  function cssVar(name) { return getComputedStyle(document.documentElement).getPropertyValue(name).trim(); }

  // [fill, border] per status, from the page palette.
  function tones() {
    var v = function (a, b) { return [cssVar(a), cssVar(b)]; };
    return {
      draft: v("--sunk", "--muted"), todo: v("--sunk", "--muted"),
      in_progress: v("--run-soft", "--run"), review: v("--rev-soft", "--rev"),
      approved: v("--accent-soft", "--accent"), done: v("--ok-soft", "--ok"),
      dropped: v("--sunk", "--line-2"), archived: v("--sunk", "--line-2"),
      blocker: v("--warn-soft", "--warn")
    };
  }

  // Wrap words into lines of about width characters, never dropping text: a
  // word longer than width is split, and the node grows by one line per line.
  function wrap(text, width) {
    var words = String(text || "").split(/\s+/), lines = [], cur = "";
    for (var i = 0; i < words.length; i++) {
      var w = words[i];
      if (!w) continue;
      while (w.length > width) {
        if (cur) { lines.push(cur); cur = ""; }
        lines.push(w.slice(0, width));
        w = w.slice(width);
      }
      if (!w) continue;
      if (cur && (cur + " " + w).length > width) {
        lines.push(cur);
        cur = "";
      }
      cur = cur ? cur + " " + w : w;
    }
    if (cur) lines.push(cur);
    return lines.length ? lines : ["(untitled)"];
  }

  function cardLabel(d) {
    var spec = d.id.charAt(0) === "S";
    var head = d.id + "  " + d.status.replace("_", " ");
    if (d.kind === "blocker") head += "  blocker";
    if (d.blocked_by && d.blocked_by.length) head += "  BLOCKED";
    var lines = [head].concat(wrap(d.title, spec ? 38 : 33));
    if (d.parent && d.total) lines.push(d.done + "/" + d.total + " done (" + Math.floor(d.done * 100 / d.total) + "%)");
    if (d.external) lines.push("other spec");
    return lines;
  }

  function style() {
    var t = tones(), ink = cssVar("--ink"), ink2 = cssVar("--ink-2"), surface = cssVar("--surface"), edge = cssVar("--edge"),
      err = cssVar("--err"), errSoft = cssVar("--err-soft"), accent = cssVar("--accent"), okSoft = cssVar("--ok-soft"), warn = cssVar("--warn");
    var tone = function (n) { return n.hasClass("blocker") ? t.blocker : (t[n.data("status")] || t.todo); };
    var pct = function (n) { return n.data("total") ? Math.round(n.data("done") * 100 / n.data("total")) : 0; };
    return [
      { selector: "node", style: {
        shape: "round-rectangle", "corner-radius": 6,
        width: function (n) { return n.data("w"); }, height: function (n) { return n.data("h"); },
        "background-color": function (n) { return tone(n)[0]; },
        "border-width": 1.5, "border-color": function (n) { return tone(n)[1]; },
        label: "data(text)", color: ink, "font-family": "Inter, system-ui, sans-serif", "font-size": 11,
        "text-wrap": "wrap", "text-max-width": function (n) { return n.data("w") - PAD; },
        "text-valign": "center", "text-halign": "center", "text-justification": "left", "line-height": 1.27,
        "min-zoomed-font-size": 6
      } },
      { selector: "node.spec", style: { "font-size": 12, "font-weight": 600, "border-width": 2 } },
      { selector: "node.blocked", style: { "border-color": err, "border-style": "dashed", "border-width": 2, "background-color": errSoft } },
      { selector: "node.external", style: { "border-style": "dotted", opacity: 0.85 } },
      { selector: "node.dropped, node.archived", style: { opacity: 0.55 } },
      { selector: "edge", style: { width: 1.25, "line-color": edge, "curve-style": "taxi", "taxi-direction": dir === "LR" ? "rightward" : "downward", "taxi-turn": 18, "taxi-turn-min-distance": 4, "taxi-radius": 6,
        "font-size": 10, color: ink2, "text-background-color": surface, "text-background-opacity": 0.95, "text-background-padding": 2 } },
      { selector: "edge.dep", style: { "curve-style": "bezier", "line-style": "dashed", "line-dash-pattern": [5, 3], width: 1.5,
        "target-arrow-shape": "triangle", "target-arrow-color": edge, "arrow-scale": 0.8 } },
      { selector: "edge.dep.open", style: { "line-color": err, "target-arrow-color": err } },
      { selector: "edge.hov, edge.hl", style: { label: "data(text)", width: 2.25, "z-index": 9 } },
      { selector: "edge.tree.hl", style: { "line-color": accent } },
      { selector: "node.match", style: { "border-color": warn, "border-width": 3 } },
      { selector: "node:selected", style: { "border-color": accent, "border-width": 3, "border-style": "solid" } },
      { selector: ".faded", style: { opacity: 0.15 } },
      { selector: ".off", style: { display: "none" } }
    ].concat(progressFills(t, okSoft));
  }

  // A parent fills green from the left with its leaf progress. Gradient
  // stops take no mapper functions, so each parent gets its own rule.
  var parents = [];
  function progressFills(t, okSoft) {
    return parents.map(function (d) {
      var c = (d.kind === "blocker" ? t.blocker : t[d.status] || t.todo)[0];
      var p = Math.round(d.done * 100 / d.total);
      return { selector: 'node[id = "' + d.id + '"]', style: {
        "background-fill": "linear-gradient", "background-gradient-direction": "to-right",
        "background-gradient-stop-colors": [okSoft, okSoft, c, c].join(" "),
        "background-gradient-stop-positions": [0, p, p, 100].map(function (x) { return x + "%"; }).join(" ")
      } };
    });
  }

  function elements(g) {
    var titles = {};
    var nodes = g.nodes.map(function (n) {
      titles[n.id] = n.title;
      var spec = n.id.charAt(0) === "S";
      var d = Object.assign({}, n);
      var lines = cardLabel(d);
      d.text = lines.join("\n");
      d.w = spec ? SPEC_W : CARD_W;
      d.h = lines.length * LINE_H + PAD;
      if (n.parent && n.total && !(n.blocked_by && n.blocked_by.length)) parents.push(d);
      return { group: "nodes", data: d, classes: n.class + (spec ? " spec" : "") };
    });
    // Layout edges run parent to child and dependency to dependent, so the
    // tree grows away from the spec and waiting work sits after what it waits on.
    var edges = g.edges.map(function (e) {
      var dep = e.label === "depends_on", flip = dep || e.label === "part_of";
      var d = { id: e.id, source: flip ? e.target : e.source, target: flip ? e.source : e.target, rel: e.label };
      d.text = dep ? e.source + " depends on " + e.target : e.label === "part_of" ? e.source + " part of " + e.target : "contains";
      return { group: "edges", data: d, classes: (dep ? "dep" : "tree") + (e.open ? " open" : "") };
    });
    return nodes.concat(edges);
  }

  // Size the box to the drawing: full width, height to fit (within limits),
  // never zoomed in past 1 so small graphs keep readable cards.
  function place(cy) {
    var vis = cy.elements(":visible");
    if (!vis.length) return;
    var bb = vis.boundingBox(), m = 20, leg = 30, W = box.clientWidth;
    var z = Math.max(0.4, Math.min(1, (W - 2 * m) / bb.w));
    var maxH = Math.max(320, Math.round(window.innerHeight * 0.75));
    box.style.height = Math.max(180, Math.min(maxH, Math.ceil(bb.h * z + 2 * m + leg))) + "px";
    cy.resize();
    var H = box.clientHeight - leg;
    z = Math.max(0.4, Math.min(z, (H - 2 * m) / bb.h, 1));
    cy.zoom(z);
    var x = bb.w * z < W - 2 * m ? (W - bb.w * z) / 2 : m;
    var y = bb.h * z < H - 2 * m ? (H - bb.h * z) / 2 : m;
    cy.pan({ x: x - bb.x1 * z, y: y - bb.y1 * z });
  }

  function layout(cy) {
    var eles = cy.elements(":visible");
    var opts = hasDagre
      ? { name: "dagre", rankDir: dir, nodeSep: 12, rankSep: 56, edgeSep: 8, fit: false, animate: false }
      : { name: "breadthfirst", directed: true, fit: false, animate: false, spacingFactor: 1.1 };
    eles.layout(opts).run();
    place(cy);
  }

  function el(tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text != null) e.textContent = text;
    return e;
  }

  function section(title, nodes, go) {
    if (!nodes.length) return null;
    var wrapEl = el("div", "gsec");
    wrapEl.appendChild(el("h3", null, title));
    var ul = el("ul", "nb");
    nodes.forEach(function (n) {
      var li = el("li"), b = el("button", "link", n.id() + " " + n.data("title"));
      b.type = "button";
      b.addEventListener("click", function () { go(n); });
      li.appendChild(b);
      li.appendChild(el("span", "badge " + n.data("status"), n.data("status")));
      ul.appendChild(li);
    });
    wrapEl.appendChild(ul);
    return wrapEl;
  }

  function showInfo(cy, n) {
    info.textContent = "";
    var d = n.data();
    info.appendChild(el("div", "mono", d.id + (d.external ? " (other spec)" : "")));
    info.appendChild(el("h2", null, d.title || "(untitled)"));
    var badges = el("div", "badges");
    badges.appendChild(el("span", "badge " + d.status, d.status));
    if (d.kind === "blocker") badges.appendChild(el("span", "badge blocker", "blocker"));
    if (d.blocked_by && d.blocked_by.length) badges.appendChild(el("span", "badge blocked", "blocked"));
    info.appendChild(badges);
    if (d.parent && d.total) {
      info.appendChild(el("div", "muted", d.done + " of " + d.total + " leaf tasks done"));
      var p = el("progress");
      p.max = d.total;
      p.value = d.done;
      info.appendChild(p);
    }
    var go = function (m) { focus(cy, m); };
    var byIds = function (ids) { return (ids || []).map(function (id) { return cy.getElementById(id); }).filter(function (m) { return m.nonempty(); }); };
    var tree = n.connectedEdges(".tree"), deps = n.connectedEdges(".dep");
    [
      section("Waiting on", byIds(d.blocked_by), go),
      section("Part of", tree.filter(function (e) { return e.target().same(n); }).sources().toArray(), go),
      section("Contains", tree.filter(function (e) { return e.source().same(n); }).targets().toArray(), go),
      section("Depends on", deps.filter(function (e) { return e.target().same(n); }).sources().toArray(), go),
      section("Needed by", deps.filter(function (e) { return e.source().same(n); }).targets().toArray(), go)
    ].forEach(function (s) { if (s) info.appendChild(s); });
    var open = el("a", "btn primary", "Open " + d.id);
    open.href = d.url;
    info.appendChild(open);
    info.hidden = false;
  }

  function clearFocus(cy) {
    cy.elements().removeClass("faded hl");
    cy.$(":selected").unselect();
    info.hidden = true;
  }

  function focus(cy, n) {
    clearFocus(cy);
    var hood = n.closedNeighborhood();
    cy.elements().not(hood).addClass("faded");
    hood.edges().addClass("hl");
    n.select();
    showInfo(cy, n);
    if (!n.renderedBoundingBox() || n.renderedPosition().x < 0 || n.renderedPosition().x > box.clientWidth ||
      n.renderedPosition().y < 0 || n.renderedPosition().y > box.clientHeight) {
      cy.animate({ center: { eles: n }, duration: 250 });
    }
  }

  function summary(cy) {
    var nodes = cy.nodes(), spec = nodes.filter(function (n) { return n.hasClass("spec") && !n.hasClass("external"); }).first();
    var blocked = nodes.filter(function (n) { return (n.data("blocked_by") || []).length > 0; }).length;
    var parts = [nodes.length + " nodes"];
    if (spec.nonempty() && spec.data("total")) parts.push(spec.data("done") + "/" + spec.data("total") + " leaf tasks done");
    if (blocked) parts.push(blocked + " blocked");
    stat.textContent = parts.join(", ");
  }

  fetch(box.dataset.src, { credentials: "same-origin" })
    .then(function (r) { if (!r.ok) throw new Error("graph data " + r.status); return r.json(); })
    .then(function (g) {
      var cy = cytoscape({
        container: box, elements: elements(g), style: style(),
        minZoom: 0.2, maxZoom: 2.5, boxSelectionEnabled: false
      });
      layout(cy);
      summary(cy);

      cy.on("tap", "node", function (ev) { focus(cy, ev.target); });
      cy.on("tap", function (ev) { if (ev.target === cy) clearFocus(cy); });
      cy.on("dbltap", "node", function (ev) { var u = ev.target.data("url"); if (u) window.location.assign(u); });
      cy.on("mouseover", "edge", function (ev) { ev.target.addClass("hov"); });
      cy.on("mouseout", "edge", function (ev) { ev.target.removeClass("hov"); });
      cy.on("mouseover", "node", function () { box.classList.add("ptr"); });
      cy.on("mouseout", "node", function () { box.classList.remove("ptr"); });

      document.querySelectorAll(".gbar [data-dir]").forEach(function (b) {
        b.addEventListener("click", function () {
          dir = b.dataset.dir;
          document.querySelectorAll(".gbar [data-dir]").forEach(function (o) {
            var on = o === b;
            o.classList.toggle("on", on);
            o.setAttribute("aria-pressed", on ? "true" : "false");
          });
          cy.style(style());
          layout(cy);
        });
      });
      $("gfit").addEventListener("click", function () { place(cy); });
      hideDone.addEventListener("change", function () {
        cy.nodes().forEach(function (n) {
          var s = n.data("status");
          n.toggleClass("off", hideDone.checked && !n.hasClass("spec") && (s === "done" || s === "dropped"));
        });
        clearFocus(cy);
        layout(cy);
      });
      find.addEventListener("input", function () {
        var q = find.value.trim().toLowerCase();
        cy.nodes().removeClass("match");
        if (!q) return;
        cy.nodes().filter(function (n) { return (n.id() + " " + n.data("title")).toLowerCase().indexOf(q) >= 0; }).addClass("match");
      });
      find.addEventListener("keydown", function (ev) {
        if (ev.key !== "Enter") return;
        ev.preventDefault();
        var m = cy.nodes(".match:visible").first();
        if (m.nonempty()) focus(cy, m);
      });
      if (dark && dark.addEventListener) dark.addEventListener("change", function () { cy.style(style()); });
      window.addEventListener("resize", function () { place(cy); });
    })
    .catch(function (e) { box.textContent = String(e); });
})();
