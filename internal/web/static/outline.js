// Skill page: keyboard shortcuts, drag and drop and the split cursor. Every
// action submits the same form a button submits, so the server stays the
// source of truth.
(function () {
  "use strict";
  var outline = document.getElementById("outline");
  if (!outline) { return; }

  function cards() { return Array.prototype.slice.call(outline.querySelectorAll(".ol-card")); }

  function submit(id) {
    var form = document.getElementById(id);
    if (!form) { return false; }
    form.requestSubmit();
    return true;
  }

  var MOVES = { ArrowUp: "up", ArrowDown: "down", ArrowLeft: "out", ArrowRight: "in" };

  document.addEventListener("keydown", function (e) {
    if (e.defaultPrevented || e.altKey || e.metaKey || e.repeat || e.isComposing) { return; }
    var card = e.target.closest && e.target.closest(".ol-card");
    if (!card || e.target !== card) { return; }
    var did = false;
    var list = cards();
    var i = list.indexOf(card);
    if (e.key === "Enter" && !e.ctrlKey && !e.shiftKey) {
      var edit = document.getElementById("link-edit-" + card.dataset.id);
      if (edit) { edit.click(); did = true; }
    } else if (e.key in MOVES && e.ctrlKey && !e.shiftKey) {
      did = submit("form-" + MOVES[e.key] + "-" + card.dataset.id);
    } else if ((e.key === "ArrowUp" || e.key === "ArrowDown") && !e.ctrlKey && !e.shiftKey) {
      var next = list[i + (e.key === "ArrowUp" ? -1 : 1)];
      if (next) { next.focus(); did = true; }
    }
    if (did) { e.preventDefault(); }
  });

  // Drag and drop: a dragged card takes its branch along. The upper half of a
  // target places it before the target, the lower half after it and the right
  // third makes it the target's last child.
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

  // place says where the card goes: after a card (with the parent it is under
  // on this page) or first under a parent. The server computes the position
  // from the current draft and refuses a neighbour that has moved.
  function place(card, where) {
    var list = cards();
    if (where === "child") {
      var kids = list.filter(function (c) { return c.dataset.parent === card.dataset.id; });
      return kids.length ? { after: kids[kids.length - 1] } : { under: card.dataset.id };
    }
    if (where === "after") { return { after: card }; }
    var sibs = list.filter(function (c) { return c.dataset.parent === card.dataset.parent; })
      .sort(function (a, b) { return Number(a.dataset.position) - Number(b.dataset.position); });
    var i = sibs.indexOf(card);
    var prev = sibs[i - 1];
    if (prev && prev === dragged) { prev = sibs[i - 2]; }
    return prev ? { after: prev } : { under: card.dataset.parent };
  }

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
    if (to.after === dragged) { return; }
    form.action = "/cards/" + dragged.dataset.id + "/move";
    form.querySelector("[name=rev]").value = dragged.dataset.rev;
    ["after", "after_rev", "parent", "first_under"].forEach(function (n) { form.querySelector("[name=" + n + "]").value = ""; });
    if (to.after) {
      form.querySelector("[name=after]").value = to.after.dataset.id;
      form.querySelector("[name=after_rev]").value = to.after.dataset.rev;
      form.querySelector("[name=parent]").value = to.after.dataset.parent;
    } else {
      form.querySelector("[name=first_under]").value = to.under;
    }
    form.requestSubmit();
  });

  outline.addEventListener("dragend", function () {
    clearDrops();
    if (dragged) { dragged.classList.remove("ol-dragging"); }
    dragged = null;
    moving = [];
  });

  // Fill the split offset from the cursor in the text, counted in characters
  // with a line break as one, which is what the server converts from.
  outline.addEventListener("click", function (e) {
    var btn = e.target.closest && e.target.closest(".ce-split");
    if (!btn) { return; }
    var form = btn.form;
    var body = form && form.querySelector("textarea[name=body]");
    var at = form && form.querySelector("[name=at]");
    if (body && at && body.selectionStart > 0) {
      at.value = Array.from(body.value.slice(0, body.selectionStart).replace(/\r\n?/g, "\n")).length;
    }
  });
})();
