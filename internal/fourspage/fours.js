"use strict";

// Yapuno four-in-a-row page enhancement, also served for the code-breaking
// game. The page works without this script: each column is a submit
// button. With it, a tap posts the move in the background and the page is
// updated in place (play-live.js) with a ticking clock and without a
// reload; a second tap while a move is on its way does nothing. The server
// checks every move.
(() => {
  const live = globalThis.YapunoLive;
  if (!globalThis.YapunoChess || !live) return;
  live.start(() => {});
})();
