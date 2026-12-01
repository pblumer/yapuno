"use strict";

// Yapuno chess page enhancement. The page works without this script (a
// typed move is posted with a form). With it: tap a piece, see where it may
// go, tap the target. Moves and every other action are posted in the
// background and the page is updated in place (play-live.js), so it is
// never reloaded. Only moves the server listed as legal can be chosen, and
// the server checks every move again.
(() => {
  const util = globalThis.YapunoChess;
  const live = globalThis.YapunoLive;
  if (!util || !live) return;
  live.start((root, page) => {
    const board = root.querySelector("#yp-board");
    if (!board) return;
    const form = root.querySelector("#yp-move-form");
    const input = root.querySelector("#yp-move");
    const promo = root.querySelector("#yp-promo");
    const announce = root.querySelector("#yp-announce");
    const squares = new Map();
    for (const b of board.querySelectorAll("[data-square]")) {
      b.dataset.label = b.getAttribute("aria-label");
      squares.set(b.dataset.square, b);
    }
    const legal = util.parseLegal(board.dataset.legal);
    const from = util.sources(legal);
    let selected = null;
    let options = new Map();

    function say(text) { if (announce) announce.textContent = text; }

    function clear() {
      for (const b of squares.values()) {
        b.classList.remove("yp-selected", "yp-target", "yp-capture");
        b.setAttribute("aria-label", b.dataset.label);
        b.removeAttribute("aria-pressed");
      }
      selected = null;
      options = new Map();
      if (promo) promo.hidden = true;
    }

    function select(square) {
      clear();
      selected = square;
      options = util.targets(legal, square);
      const b = squares.get(square);
      b.classList.add("yp-selected");
      b.setAttribute("aria-pressed", "true");
      for (const to of options.keys()) {
        const t = squares.get(to);
        t.classList.add("yp-target");
        if (t.classList.contains("yp-w") || t.classList.contains("yp-b")) t.classList.add("yp-capture");
        t.setAttribute("aria-label", t.dataset.label + ", hierhin ziehen");
      }
      say(b.dataset.label + " gewählt. " + options.size + (options.size === 1 ? " mögliches Feld." : " mögliche Felder."));
    }

    function send(move) {
      if (!form || !input || page.busy()) return;
      input.value = move;
      for (const b of squares.values()) b.disabled = true;
      say("Zug wird gesendet …");
      page.submit(form).then(() => {
        // Still this board: the move did not go through, so it may be tried again.
        if (board.isConnected) {
          for (const b of squares.values()) b.disabled = false;
          clear();
        }
      });
    }

    if (legal.length === 0 || !form || !input) return;
    for (const b of squares.values()) b.disabled = false;
    board.addEventListener("click", (event) => {
      const b = event.target.closest("[data-square]");
      if (!b || page.busy()) return;
      const square = b.dataset.square;
      if (selected && options.has(square)) {
        const moves = options.get(square);
        if (moves.length === 1) { send(moves[0]); return; }
        if (promo) {
          promo.hidden = false;
          promo.dataset.to = square;
          const first = promo.querySelector("button");
          if (first) first.focus();
          say("Der Bauer wird umgewandelt. Wähle eine Figur.");
        }
        return;
      }
      if (from.has(square) && square !== selected) { select(square); return; }
      clear();
      say("");
    });
    if (promo) {
      promo.addEventListener("click", (event) => {
        const b = event.target.closest("[data-promo]");
        if (!b) return;
        const move = util.promotionChoice(options.get(promo.dataset.to) || [], b.dataset.promo);
        if (move) { send(move); return; }
        clear();
        say("Abgebrochen.");
      });
    }
  });
})();
