// Graph page: draws /graph/data with cytoscape and the fcose layout.
// Each node is a skill, coloured by category; an arrow points from a skill to
// a skill it mentions. Clicking a node fades everything outside its
// neighbourhood; double-click opens the skill. Every text from the server goes
// into the page as text, never as markup.
(function () {
  "use strict";
  var box = document.getElementById("graph");
  if (!box || typeof cytoscape === "undefined") return;

  var $ = function (id) { return document.getElementById(id); };
  var info = $("ginfo"), legend = $("glegend"), stat = $("gstat"), find = $("gfind");
  var dark = window.matchMedia ? window.matchMedia("(prefers-color-scheme: dark)") : null;
  var hasFcose = !!cytoscape("layout", "fcose");

  // Categorical palettes, one per scheme; categories past the last colour share
  // the muted colour.
  var PALETTE = {
    light: ["#2f6fdb", "#d9480f", "#2b8a3e", "#ae3ec9", "#c92a2a", "#0b7285", "#b35c00", "#5c7cfa", "#a61e4d", "#5f3dc4"],
    dark: ["#6ea8fe", "#ff922b", "#69db7c", "#da77f2", "#ff6b6b", "#3bc9db", "#ffd43b", "#91a7ff", "#f783ac", "#b197fc"],
    epaper: ["#1f4fbf", "#c41e1e", "#1a7f2e", "#d9530f", "#7a2fa0", "#7a4a1c"]
  };

  function cssVar(name) { return getComputedStyle(document.documentElement).getPropertyValue(name).trim(); }
  function isDark() { return !!(dark && dark.matches); }
  function isEpaper() {
    return document.documentElement.dataset.contrast === "epaper" || !!(window.matchMedia && window.matchMedia("(prefers-contrast: more)").matches);
  }
  function colorOf(gi) {
    var p = PALETTE[isEpaper() ? "epaper" : isDark() ? "dark" : "light"];
    return gi >= 0 && gi < p.length ? p[gi] : cssVar("--muted");
  }

  function style() {
    var ink = cssVar("--ink"), surface = cssVar("--surface"), edge = cssVar("--edge"), accent = cssVar("--accent"), warn = cssVar("--warn");
    var epaper = isEpaper();
    return [
      { selector: "node", style: {
        "background-color": function (n) { return colorOf(n.data("gi")); },
        width: function (n) { return 10 + Math.min(26, 4 * Math.sqrt(n.data("links") || 0)); },
        height: function (n) { return 10 + Math.min(26, 4 * Math.sqrt(n.data("links") || 0)); },
        "border-width": 1, "border-color": surface,
        label: "", color: ink, "font-size": 11, "min-zoomed-font-size": 0, "text-valign": "bottom", "text-margin-y": 3,
        "text-wrap": "ellipsis", "text-max-width": 150,
        "text-outline-color": surface, "text-outline-width": 2, "text-outline-opacity": 0.9
      } },
      { selector: "node.draft", style: { "border-style": "dashed", "border-width": 2, "border-color": ink } },
      { selector: "node.lbl, node.hl, node.hov, node.match, node:selected, node.all-labels", style: { label: "data(label)" } },
      { selector: "edge", style: {
        width: epaper ? 2 : 1, "line-color": edge, opacity: epaper ? 1 : 0.55, "curve-style": "bezier",
        "target-arrow-shape": "triangle", "target-arrow-color": edge, "arrow-scale": 0.7
      } },
      { selector: "node.hl, node.hov", style: { "min-zoomed-font-size": 0, "z-index": 10 } },
      { selector: "edge.hl, edge.hov", style: { opacity: 1, width: 2, "line-color": accent, "target-arrow-color": accent, "z-index": 9 } },
      { selector: "node.match", style: { "border-width": 3, "border-color": warn, "min-zoomed-font-size": 0, "z-index": 11 } },
      { selector: "node:selected", style: { "border-width": 3, "border-color": accent, "font-weight": 600, "z-index": 12 } },
      { selector: ".faded", style: epaper ? { "background-color": surface, "border-style": "dashed", "border-width": 1, "border-color": ink, "line-style": "dotted", "text-opacity": 0 } : { opacity: 0.12, "text-opacity": 0 } },
      { selector: ".off, .iso", style: { display: "none" } }
    ];
  }

  function layout(cy, animate) {
    var opts = hasFcose ? {
      name: "fcose", quality: "default", randomize: true, animate: animate, animationDuration: 400,
      nodeDimensionsIncludeLabels: false, packComponents: true, tile: true,
      tilingPaddingVertical: 14, tilingPaddingHorizontal: 14,
      nodeRepulsion: 20000, idealEdgeLength: 90, edgeElasticity: 0.4, gravity: 0.3, gravityRange: 3.2,
      nodeSeparation: 80, numIter: 2500, padding: 24
    } : { name: "cose", animate: false, componentSpacing: 60, nodeRepulsion: 9000, padding: 24 };
    cy.elements(":visible").layout(opts).run();
  }

  function el(tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text != null) e.textContent = text;
    return e;
  }

  fetch(box.dataset.src, { credentials: "same-origin" })
    .then(function (r) { if (!r.ok) throw new Error("graph data " + r.status); return r.json(); })
    .then(draw)
    .catch(function (e) { box.textContent = String(e); });

  function draw(g) {
    var counts = {}, order = [], ids = {};
    g.nodes.forEach(function (n) {
      ids[n.id] = true;
      if (!(n.category in counts)) { counts[n.category] = 0; order.push(n.category); }
      counts[n.category]++;
    });
    order.sort(function (a, b) { return counts[b] - counts[a] || (a < b ? -1 : 1); });
    var gi = {};
    order.forEach(function (k, i) { gi[k] = i; });
    var edges = g.edges.filter(function (e) { return ids[e.source] && ids[e.target]; });

    var big = g.nodes.length > 150;
    var cy = cytoscape({
      container: box,
      elements: g.nodes.map(function (n) {
        var d = Object.assign({}, n, { gi: gi[n.category] });
        return { group: "nodes", data: d, classes: n.published ? "" : "draft" };
      }).concat(edges.map(function (e) { return { group: "edges", data: e }; })),
      style: style(),
      minZoom: 0.05, maxZoom: 4,
      textureOnViewport: big, hideEdgesOnViewport: big, boxSelectionEnabled: false
    });

    var skillsAll = cy.nodes();
    stat.textContent = skillsAll.length + " skills, " + cy.edges().length + " mentions" + (hasFcose ? "" : " (fallback layout)");
    if (!skillsAll.length) { info.hidden = false; info.replaceChildren(el("p", "muted", "No skills to draw.")); }

    // Labels: the best linked skills get theirs first, and more follow as the
    // view zooms in, so the overview is never a wall of overlapping text.
    var ranked = skillsAll.sort(function (a, b) { return (b.data("links") - a.data("links")) || (a.data("label") < b.data("label") ? -1 : 1); });
    var baseZoom = 1, pending = false;
    function updateLabels() {
      pending = false;
      var r = cy.zoom() / baseZoom, vis = ranked.filter(":visible");
      var budget = r >= 2.5 ? vis.length : Math.max(8, Math.round(vis.length * Math.min(1, 0.1 * r * r)));
      var z = cy.zoom();
      cy.style().selector("node").style({ "font-size": Math.max(4, 12 / z), "text-max-width": 160 / z, "text-margin-y": 3 / z }).update();
      cy.batch(function () {
        cy.nodes().removeClass("lbl");
        vis.slice(0, budget).addClass("lbl");
      });
    }
    function fitAll(animate) {
      var eles = cy.elements(":visible");
      // A small graph would fit at a zoom that blows nodes and text up.
      var done = function () { if (cy.zoom() > 1.4) { cy.zoom(1.4); cy.center(eles); } baseZoom = cy.zoom(); updateLabels(); };
      if (animate) cy.animate({ fit: { eles: eles, padding: 30 } }, { duration: 250, complete: done });
      else { cy.fit(eles, 30); done(); }
    }
    cy.on("zoom", function () { if (!pending) { pending = true; window.requestAnimationFrame(updateLabels); } });

    layout(cy, false);
    fitAll(false);

    // Legend: one toggle per category.
    if (order.length > 0) {
      legend.hidden = false;
      legend.appendChild(el("div", "muted", "Colour by category"));
      order.forEach(function (k) {
        var b = el("button", "lg"), sw = el("span", "sw");
        b.type = "button";
        b.setAttribute("aria-pressed", "true");
        sw.style.backgroundColor = colorOf(gi[k]);
        b.append(sw, el("span", "lgname", k), el("span", "muted", String(counts[k])));
        b.title = "Show or hide " + k;
        b.addEventListener("click", function () {
          var on = b.getAttribute("aria-pressed") !== "true";
          b.setAttribute("aria-pressed", String(on));
          cy.nodes().filter(function (n) { return n.data("category") === k; })[on ? "removeClass" : "addClass"]("off");
        });
        legend.appendChild(b);
      });
    }

    var focused = null;
    function clearFocus() {
      focused = null;
      cy.elements().removeClass("faded hl");
      cy.nodes().unselect();
      info.hidden = true;
      info.replaceChildren();
    }

    function focus(n, move) {
      cy.elements().removeClass("hl").addClass("faded");
      var es = n.connectedEdges(":visible"), hood = es.union(es.connectedNodes()).union(n);
      hood.removeClass("faded").addClass("hl");
      cy.nodes().unselect();
      n.select();
      focused = n;
      showInfo(n);
      // Keep the node in the part of the canvas the details panel leaves free.
      var free = box.clientWidth - info.offsetWidth - 16, rp = n.renderedPosition();
      if (move || rp.x > free - 40) {
        var z = move ? Math.max(cy.zoom(), 1) : cy.zoom();
        cy.animate({ zoom: z, pan: { x: free / 2 - n.position("x") * z, y: box.clientHeight / 2 - n.position("y") * z } }, { duration: 250 });
      }
    }

    function neighbourList(others) {
      var list = el("ul", "nb");
      others.sort(function (a, b) { return a.data("label") < b.data("label") ? -1 : 1; }).forEach(function (o) {
        var li = el("li"), b = el("button", "link", o.data("label"));
        b.type = "button";
        b.addEventListener("click", function () { focus(o, true); });
        li.appendChild(b);
        list.appendChild(li);
      });
      return list;
    }

    function showInfo(n) {
      var d = n.data(), parts = [];
      parts.push(el("h2", null, d.label));
      parts.push(el("div", "muted", d.category + (d.published ? "" : ", unpublished") + (d.changed ? ", changed" : "")));
      if (d.description) parts.push(el("p", null, d.description));
      if (typeof d.url === "string" && d.url.indexOf("/skills/") === 0) {
        var open = el("a", "btn primary", "Open skill");
        open.href = d.url;
        parts.push(open);
      }
      var out = n.outgoers("node"), inc = n.incomers("node");
      parts.push(el("h3", null, "Mentions (" + out.length + ")"));
      if (out.length) parts.push(neighbourList(out.toArray()));
      parts.push(el("h3", null, "Mentioned by (" + inc.length + ")"));
      if (inc.length) parts.push(neighbourList(inc.toArray()));
      info.replaceChildren.apply(info, parts);
      info.hidden = false;
    }

    cy.on("tap", "node", function (ev) { focus(ev.target, false); });
    cy.on("tap", function (ev) { if (ev.target === cy) clearFocus(); });
    cy.on("dbltap", "node", function (ev) {
      var u = ev.target.data("url");
      if (typeof u === "string" && u.indexOf("/skills/") === 0) window.location.assign(u);
    });
    cy.on("mouseover", "node", function (ev) {
      var n = ev.target;
      n.addClass("hov");
      if (!focused) n.connectedEdges().addClass("hov");
      box.title = n.data("label");
    });
    cy.on("mouseout", "node", function (ev) { ev.target.removeClass("hov"); ev.target.connectedEdges().removeClass("hov"); box.removeAttribute("title"); });
    var wrap = $("gwrap"), fullBtn = $("gfull");
    function setFull(on) {
      wrap.classList.toggle("is-full", on);
      fullBtn.setAttribute("aria-pressed", on ? "true" : "false");
      cy.resize();
      fitAll(true);
    }
    fullBtn.addEventListener("click", function () { setFull(!wrap.classList.contains("is-full")); });
    document.addEventListener("keydown", function (ev) {
      if (ev.key !== "Escape") return;
      if (wrap.classList.contains("is-full")) setFull(false);
      else if (focused) clearFocus();
    });

    // Find: highlight skills whose name contains the text; Enter focuses the
    // first match.
    var matches = cy.collection();
    find.addEventListener("input", function () {
      var t = find.value.trim().toLowerCase();
      cy.nodes().removeClass("match");
      matches = t ? skillsAll.filter(function (n) { return n.data("label").toLowerCase().indexOf(t) >= 0; }) : cy.collection();
      matches.addClass("match");
      stat.textContent = t ? matches.length + " matching" : skillsAll.length + " skills, " + cy.edges().length + " mentions";
    });
    find.addEventListener("keydown", function (ev) {
      if (ev.key !== "Enter") return;
      ev.preventDefault();
      var vis = matches.filter(":visible");
      if (vis.length === 1) focus(vis[0], true);
      else if (vis.length) cy.animate({ fit: { eles: vis, padding: 60 } }, { duration: 250 });
    });

    $("glabels").addEventListener("change", function (ev) { cy.nodes()[ev.target.checked ? "addClass" : "removeClass"]("all-labels"); });
    $("gisolated").addEventListener("change", function (ev) {
      skillsAll.filter(function (n) { return !n.data("links"); })[ev.target.checked ? "addClass" : "removeClass"]("iso");
      relayout();
    });
    function relayout() {
      layout(cy, false);
      fitAll(true);
    }
    $("gfit").addEventListener("click", function () { fitAll(true); });
    $("grelayout").addEventListener("click", relayout);
    if (dark && dark.addEventListener) {
      dark.addEventListener("change", function () {
        cy.style(style());
        updateLabels();
        legend.querySelectorAll(".lg").forEach(function (b, i) { b.querySelector(".sw").style.backgroundColor = colorOf(i); });
      });
    }
  }
})();
