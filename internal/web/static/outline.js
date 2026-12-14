// Keyboard shortcuts of the outline page. Navigation follows the card title
// links; every move key submits the same form the matching button submits, so
// the server stays the source of truth.
(function () {
  "use strict";
  var outline = document.getElementById("outline");
  if (!outline) { return; }

  var MOVES = {
    ArrowUp: "form-up",
    ArrowDown: "form-down",
    ArrowLeft: "form-outdent",
    ArrowRight: "form-indent"
  };

  function cards() { return Array.prototype.slice.call(outline.querySelectorAll(".ol-card")); }

  function active() { return outline.querySelector('.ol-card[aria-current="true"]'); }

  function go(card) {
    var link = card && card.querySelector("h2 a");
    if (!link) { return false; }
    link.click();
    return true;
  }

  function siblings(card) {
    return cards().filter(function (c) { return c.dataset.parent === card.dataset.parent; })
      .sort(function (a, b) { return Number(a.dataset.position) - Number(b.dataset.position); });
  }

  function navigate(card, key) {
    var sib = siblings(card);
    var i = sib.indexOf(card);
    if (key === "ArrowUp") { return go(sib[i - 1]); }
    if (key === "ArrowDown") { return go(sib[i + 1]); }
    if (key === "ArrowLeft") {
      return go(cards().filter(function (c) { return c.dataset.id === card.dataset.parent; })[0]);
    }
    return go(cards().filter(function (c) { return c.dataset.parent === card.dataset.id; })
      .sort(function (a, b) { return Number(a.dataset.position) - Number(b.dataset.position); })[0]);
  }

  function submit(id) {
    var form = document.getElementById(id);
    if (!form) { return false; }
    form.requestSubmit();
    return true;
  }

  // edit opens the full-screen editor through the active card's link-edit.
  function edit() {
    var link = document.getElementById("link-edit");
    if (!link) { return false; }
    link.click();
    return true;
  }

  // Shortcuts act only while the active card itself holds focus (it is
  // tabindex=0), so Tab keeps moving focus normally everywhere else.
  document.addEventListener("keydown", function (e) {
    if (e.defaultPrevented || e.altKey || e.metaKey || e.repeat || e.isComposing) { return; }
    var card = active();
    if (!card || e.target !== card) { return; }
    var did = false;
    if (e.key === "Enter" && !e.ctrlKey && !e.shiftKey) {
      did = edit();
    } else if (e.key === "Tab" && !e.ctrlKey) {
      did = submit(e.shiftKey ? "form-outdent" : "form-indent");
    } else if (e.key in MOVES && e.ctrlKey && !e.shiftKey) {
      did = submit(MOVES[e.key]);
    } else if (e.key in MOVES && !e.ctrlKey && !e.shiftKey) {
      did = navigate(card, e.key);
    }
    if (did) { e.preventDefault(); }
  });

  // Drag and drop: a dragged card takes its branch along. The upper half of a
  // target places it before the target, the lower half after it and the right
  // third makes it the target's last child. The drop submits the hidden move
  // form; the server refuses a move into the card's own branch as well.
  var DROPS = ["ol-drop-before", "ol-drop-after", "ol-drop-child"];
  var dragged = null;
  var moving = [];

  function branch(card) {
    var ids = [card.dataset.id];
    for (var i = 0; i < ids.length; i++) {
      cards().forEach(function (c) { if (c.dataset.parent === ids[i]) { ids.push(c.dataset.id); } });
    }
    return ids;
  }

  function clearDrops() {
    cards().forEach(function (c) { c.classList.remove.apply(c.classList, DROPS); });
  }

  function zone(card, e) {
    var r = card.getBoundingClientRect();
    if (card.dataset.parent === "0" || e.clientX > r.left + r.width * 2 / 3) { return "child"; }
    return e.clientY < r.top + r.height / 2 ? "before" : "after";
  }

  function target(e) {
    var card = e.target.closest && e.target.closest(".ol-card");
    if (!card || !dragged || moving.indexOf(card.dataset.id) >= 0) { return null; }
    return card;
  }

  // place returns the new parent and position; positions count the siblings
  // without the dragged card, so a move down its own list shifts by one.
  function place(card, where) {
    if (where === "child") { return [card.dataset.id, Number(card.dataset.childrenCount)]; }
    var pos = Number(card.dataset.position) + (where === "after" ? 1 : 0);
    if (dragged.dataset.parent === card.dataset.parent && Number(dragged.dataset.position) < pos) { pos--; }
    return [card.dataset.parent, pos];
  }

  // Links inside a card would otherwise start a native link drag; with
  // draggable=false the drag starts from the card around them.
  Array.prototype.forEach.call(outline.querySelectorAll(".ol-card a"), function (a) { a.draggable = false; });

  outline.addEventListener("dragstart", function (e) {
    var card = e.target.closest && e.target.closest(".ol-card");
    if (!card || !card.draggable) { return; }
    dragged = card;
    moving = branch(card);
    card.classList.add("ol-dragging");
    e.dataTransfer.effectAllowed = "move";
    e.dataTransfer.setData("text/plain", card.dataset.id);
  });

  outline.addEventListener("dragover", function (e) {
    var card = target(e);
    clearDrops();
    if (!card) { return; }
    e.preventDefault();
    e.dataTransfer.dropEffect = "move";
    card.classList.add("ol-drop-" + zone(card, e));
  });

  outline.addEventListener("drop", function (e) {
    var card = target(e);
    clearDrops();
    var form = document.getElementById("form-move");
    if (!card || !form) { return; }
    e.preventDefault();
    var to = place(card, zone(card, e));
    if (to[0] === dragged.dataset.parent && Number(to[1]) === Number(dragged.dataset.position)) { return; }
    form.querySelector("[name=id]").value = dragged.dataset.id;
    form.querySelector("[name=parent]").value = to[0];
    form.querySelector("[name=position]").value = to[1];
    form.requestSubmit();
  });

  outline.addEventListener("dragend", function () {
    clearDrops();
    if (dragged) { dragged.classList.remove("ol-dragging"); }
    dragged = null;
    moving = [];
  });

  // A draggable card would swallow text selection in its own form fields, so
  // dragging pauses while one of them has focus.
  outline.addEventListener("focusin", function (e) {
    var card = e.target.closest(".ol-card");
    if (card && card.draggable && /^(INPUT|TEXTAREA)$/.test(e.target.tagName)) { card.draggable = false; card.dataset.paused = "1"; }
  });
  outline.addEventListener("focusout", function (e) {
    var card = e.target.closest(".ol-card");
    if (card && card.dataset.paused) { card.draggable = true; delete card.dataset.paused; }
  });

  // Focus the active card after load so shortcuts work without a click and
  // chained presses keep working across page loads.
  (function focusActive() {
    var el = document.activeElement;
    if (el && /^(INPUT|TEXTAREA|SELECT)$/.test(el.tagName)) { return; }
    var card = active();
    if (card) { card.focus({ preventScroll: true }); }
  })();
})();
