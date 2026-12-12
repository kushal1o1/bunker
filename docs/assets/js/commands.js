// Colors bunker commands in bash code blocks: the program name, its
// subcommands and flags. The code highlighter treats them as plain text,
// so this wraps them in spans for the CSS. Output blocks are left alone.
(function () {
  var subcommands = new Set([
    "agent", "apply", "backup", "check", "config", "install", "keygen", "list",
    "restore", "retention", "run", "server", "status", "storage", "sync",
    "uninstall", "verify", "version",
  ]);
  // Words after which a new command starts.
  var starters = new Set(["sudo", "|", "&&", "||", ";", "$"]);

  function span(cls, text) {
    var s = document.createElement("span");
    s.className = cls;
    s.textContent = text;
    return s;
  }

  function colorBlock(code) {
    var atStart = true; // the next word is a command name
    var inBunker = false; // the words so far are bunker and its subcommands

    Array.prototype.slice.call(code.childNodes).forEach(function (node) {
      var text = node.textContent;
      if (node.nodeType !== Node.TEXT_NODE) {
        // A highlighter token: whitespace, an operator, a comment, a string.
        if (text.indexOf("\n") !== -1) { atStart = true; inBunker = false; }
        else if (starters.has(text.trim())) { atStart = true; inBunker = false; }
        else if (text.trim() !== "") { atStart = false; inBunker = false; }
        return;
      }
      var frag = document.createDocumentFragment();
      text.split(/(\s+)/).forEach(function (word) {
        if (word === "") return;
        if (/^\s+$/.test(word)) {
          if (word.indexOf("\n") !== -1) { atStart = true; inBunker = false; }
          frag.appendChild(document.createTextNode(word));
        } else if (atStart && word === "bunker") {
          frag.appendChild(span("cmd-bin", word));
          atStart = false; inBunker = true;
        } else if (inBunker && subcommands.has(word)) {
          frag.appendChild(span("cmd-sub", word));
        } else if (/^--?[a-zA-Z][\w-]*$/.test(word)) {
          frag.appendChild(span("cmd-flag", word));
          inBunker = false;
        } else {
          frag.appendChild(document.createTextNode(word));
          atStart = starters.has(word);
          inBunker = false;
        }
      });
      code.replaceChild(frag, node);
    });
  }

  function run() {
    document.querySelectorAll(".language-bash code").forEach(colorBlock);
  }

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", run);
  else run();
})();
