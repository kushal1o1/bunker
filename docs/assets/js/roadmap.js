// Draws the roadmap road from the GitHub releases: one signpost per stable
// release, the cat at the newest one, then the planned part of the road.
// Release cards follow the road. Runs only on a page with #release-road; when
// GitHub cannot be reached and nothing is cached, the fallback text stays.
(function () {
  var API = "https://api.github.com/repos/kushal1o1/bunker/releases?per_page=100";
  var CACHE_KEY = "bunker-releases";
  var CACHE_MS = 60 * 60 * 1000;
  var STABLE = /^v\d+\.\d+\.\d+$/;

  function esc(s) {
    return String(s).replace(/[&<>"']/g, function (c) {
      return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
    });
  }

  function fmtDate(iso, withDay) {
    var d = new Date(iso);
    var opts = withDay
      ? { year: "numeric", month: "short", day: "numeric" }
      : { year: "numeric", month: "short" };
    return d.toLocaleDateString("en-US", opts);
  }

  // The short label after a colon in the release title:
  // "v0.7.0: restore, notify" gives "restore, notify".
  function signLabel(r) {
    var name = r.name || "";
    var i = name.indexOf(":");
    return i === -1 ? "" : name.slice(i + 1).trim();
  }

  // The first plain paragraph of the release notes, cut to one sentence.
  function summary(body) {
    var lines = (body || "").split(/\r?\n/);
    var para = [];
    var inCode = false;
    for (var i = 0; i < lines.length; i++) {
      var l = lines[i].trim();
      if (l.indexOf("```") === 0) { inCode = !inCode; continue; }
      if (inCode) continue;
      var skip = l === "" || /^(#|\||>|-|\*\*Full Changelog|_Initial)/.test(l);
      if (skip) {
        if (para.length) break;
        continue;
      }
      para.push(l);
    }
    var text = para.join(" ")
      .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
      .replace(/[`*_]/g, "");
    var end = text.search(/\.(\s|$)/);
    if (end !== -1) text = text.slice(0, end + 1);
    if (text.length > 220) text = text.slice(0, 217) + "...";
    return text;
  }

  // Splits a label into at most two lines of about max characters.
  function wrap(text, max) {
    var words = text.split(/\s+/);
    var lines = [""];
    for (var i = 0; i < words.length; i++) {
      var cur = lines[lines.length - 1];
      var next = cur ? cur + " " + words[i] : words[i];
      if (next.length > max && cur) {
        if (lines.length === 2) {
          lines[1] = lines[1] + "...";
          return lines;
        }
        lines.push(words[i]);
      } else {
        lines[lines.length - 1] = next;
      }
    }
    return lines;
  }

  // A smooth path through the points (Catmull-Rom as cubic Beziers).
  function smooth(pts) {
    var d = "M" + pts[0][0] + " " + pts[0][1];
    for (var i = 0; i < pts.length - 1; i++) {
      var p0 = pts[i - 1] || pts[i], p1 = pts[i], p2 = pts[i + 1], p3 = pts[i + 2] || p2;
      d += " C" + (p1[0] + (p2[0] - p0[0]) / 6).toFixed(0) + " " + (p1[1] + (p2[1] - p0[1]) / 6).toFixed(0) +
        " " + (p2[0] - (p3[0] - p1[0]) / 6).toFixed(0) + " " + (p2[1] - (p3[1] - p1[1]) / 6).toFixed(0) +
        " " + p2[0] + " " + p2[1];
    }
    return d;
  }

  function road(d, w, edge, fill, dash) {
    return '<path d="' + d + '" fill="none" stroke="' + edge + '" stroke-width="' + (w + 6) +
      '" stroke-linecap="round"' + (dash ? ' stroke-dasharray="' + dash + '"' : "") + "/>" +
      '<path d="' + d + '" fill="none" stroke="' + fill + '" stroke-width="' + w + '" stroke-linecap="round"/>' +
      '<path d="' + d + '" fill="none" stroke="#f4f1ea" stroke-width="2.5" stroke-dasharray="12 10"/>';
  }

  var DEFS =
    '<filter id="rm-rough" x="-5%" y="-5%" width="110%" height="110%">' +
    '<feTurbulence type="fractalNoise" baseFrequency="0.035" numOctaves="2" seed="7"/>' +
    '<feDisplacementMap in="SourceGraphic" scale="3.2"/></filter>' +
    '<g id="rm-cat">' +
    '<path d="M150 196C196 196 206 150 182 128" fill="none" stroke="#2b2d31" stroke-width="14" stroke-linecap="round"/>' +
    '<path d="M62 200C52 150 70 112 100 104C130 112 148 150 138 200Z" fill="#2b2d31" stroke="#222" stroke-width="3"/>' +
    '<path d="M58 82L56 28L86 50Q100 46 114 50L144 28L142 82Q142 116 100 118Q58 116 58 82Z" fill="#2b2d31" stroke="#222" stroke-width="3" stroke-linejoin="round"/>' +
    '<path d="M64 40L66 62L80 52Z M136 40L134 62L120 52Z" fill="#e8a09a"/>' +
    '<ellipse cx="82" cy="80" rx="9" ry="10" fill="#6cc070"/><ellipse cx="118" cy="80" rx="9" ry="10" fill="#6cc070"/>' +
    '<path d="M82 72v16M118 72v16" stroke="#222" stroke-width="3.5" stroke-linecap="round"/>' +
    '<path d="M95 96l5 5 5-5Z" fill="#e8a09a"/>' +
    '<path d="M74 100l-24-3M74 106l-22 6M126 100l24-3M126 106l22 6" stroke="#bbb" stroke-width="2" stroke-linecap="round"/>' +
    '<path d="M74 118Q100 128 126 118" fill="none" stroke="#c0503f" stroke-width="7" stroke-linecap="round"/>' +
    '<path d="M93 128v-6a7 7 0 0 1 14 0v6" fill="none" stroke="#222" stroke-width="3"/>' +
    '<rect x="88" y="127" width="24" height="20" rx="3" fill="#e2b04a" stroke="#222" stroke-width="2.5"/>' +
    '<circle cx="100" cy="135" r="2.6" fill="#222"/><path d="M100 136v5" stroke="#222" stroke-width="2.5"/>' +
    '<ellipse cx="84" cy="200" rx="13" ry="7" fill="#2b2d31" stroke="#222" stroke-width="2.5"/>' +
    '<ellipse cx="116" cy="200" rx="13" ry="7" fill="#2b2d31" stroke="#222" stroke-width="2.5"/>' +
    "</g>";

  function textLines(x, y, lines, attrs) {
    return lines.map(function (l, i) {
      return '<text x="' + x + '" y="' + (y + i * 15) + '"' + (attrs || "") + ">" + esc(l) + "</text>";
    }).join("");
  }

  function drawRoad(releases, plan) {
    var step = 122, x0 = 70;
    var pts = [];
    for (var i = 0; i < releases.length; i++) {
      pts.push([x0 + i * step, Math.round(318 + 22 * Math.sin(i * 1.2 + 0.4))]);
    }
    var last = pts[pts.length - 1], xL = last[0], yL = last[1];

    var shapes = [], texts = [];
    var done = [[x0 - 80, pts[0][1] + 12]].concat(pts);
    var ahead = [last, [xL + 90, yL - 26], [xL + 170, yL - 18], [xL + 220, yL - 26]];
    var side = [[xL - 68, yL + 36], [xL - 40, yL + 90], [xL - 12, yL + 132]];
    shapes.push(road(smooth(side), 24, "#777", "#c9c5bc"));
    shapes.push(road(smooth(ahead), 30, "#999", "#dcd7cc", "14 9"));
    shapes.push(road(smooth(done), 34, "#555", "#a3a09a"));

    // The town at the end of the road: more databases.
    [[210, 70, "#7fa7c4", 28], [242, 96, "#c9a46b", 28], [274, 60, "#d98f7e", 28], [306, 84, "#9fbf9f", 22]]
      .forEach(function (b) {
        var bx = xL + b[0], top = yL - b[1];
        shapes.push('<rect x="' + bx + '" y="' + top + '" width="' + b[3] + '" height="' + b[1] +
          '" fill="' + b[2] + '" stroke="#222" stroke-width="2.5"/>');
        for (var wy = top + 10; wy < yL - 8; wy += 16) {
          shapes.push('<rect x="' + (bx + 6) + '" y="' + wy + '" width="6" height="7" fill="#f7e7a6" stroke="#222" stroke-width="1"/>');
        }
      });

    // Cones where the planned part starts.
    [[64, -8], [92, -14]].forEach(function (c) {
      var x = xL + c[0], y = yL + c[1];
      shapes.push('<path d="M' + (x - 9) + " " + y + "L" + x + " " + (y - 24) + "L" + (x + 9) + " " + y +
        'Z" fill="#ef8a3c" stroke="#222" stroke-width="2"/><path d="M' + (x - 5) + " " + (y - 9) +
        'h10" stroke="#fff" stroke-width="3"/>');
    });

    // The road-closed barrier on the side road.
    var bx = xL - 52, by = yL + 124;
    shapes.push('<rect x="' + bx + '" y="' + by + '" width="84" height="16" fill="#fff" stroke="#222" stroke-width="2.5"/>');
    var stripes = "";
    for (var s = 12; s <= 76; s += 16) stripes += "M" + (bx + s) + " " + by + "l-10 16";
    shapes.push('<path d="' + stripes + '" stroke="#d0453a" stroke-width="7"/>');
    shapes.push('<path d="M' + (bx + 8) + " " + (by + 16) + "v24M" + (bx + 76) + " " + (by + 16) +
      'v24" stroke="#222" stroke-width="3"/>');

    // One signpost per release; the newest is green.
    releases.forEach(function (r, i) {
      var x = pts[i][0], y = pts[i][1], top = y - 100;
      var newest = i === releases.length - 1;
      var col = newest ? "#3c8a4f" : "#222";
      var label = signLabel(r);
      var lines = label ? wrap(label, 17) : [fmtDate(r.published_at, false)];
      shapes.push('<path d="M' + x + " " + (y - 24) + "V" + (top + 50) +
        '" stroke="#6b4f2a" stroke-width="5" stroke-linecap="round"/>');
      shapes.push('<a href="' + esc(r.html_url) + '"><rect x="' + (x - 56) + '" y="' + top +
        '" width="112" height="52" rx="6" fill="#fbf8f1" stroke="' + col + '" stroke-width="2.5"/></a>');
      texts.push('<a href="' + esc(r.html_url) + '">' +
        '<text x="' + x + '" y="' + (top + 17) + '" font-weight="700" font-size="13" fill="' + col + '">' +
        esc(r.tag_name) + "</text>" + textLines(x, top + 32, lines) + "</a>");
    });

    // The planned part, from the page.
    var nx = xL + 132, ntop = yL - 156;
    shapes.push('<path d="M' + nx + " " + (yL - 40) + "V" + (ntop + 66) +
      '" stroke="#6b4f2a" stroke-width="5" stroke-linecap="round"/>');
    shapes.push('<rect x="' + (nx - 64) + '" y="' + ntop + '" width="128" height="' + (28 + 15 * plan.next.length) +
      '" rx="6" fill="#fbf8f1" stroke="#b8892a" stroke-width="2.5" stroke-dasharray="7 5"/>');
    shapes.push('<use href="#rm-cat" transform="translate(' + (xL + 14) + " " + (yL - 44) + ') scale(0.21)"/>');

    texts.push('<text x="' + nx + '" y="' + (ntop + 17) + '" font-weight="700" font-size="13" fill="#b8892a">next</text>' +
      textLines(nx, ntop + 33, plan.next));
    texts.push('<text x="' + (xL + 260) + '" y="' + (yL + 22) + '" font-weight="700" font-size="13" fill="#555">more databases</text>' +
      textLines(xL + 260, yL + 38, plan.later));
    texts.push('<text x="' + (xL + 56) + '" y="' + (yL + 28) + '" font-size="12" font-weight="700" fill="#3c8a4f">you are here</text>');
    texts.push('<g text-anchor="start"><text x="' + (xL + 46) + '" y="' + (yL + 112) +
      '" font-weight="700" font-size="13" fill="#d0453a">not planned</text>' +
      textLines(xL + 46, yL + 128, plan.not) + "</g>");

    var minY = Math.min.apply(null, pts.map(function (p) { return p[1] - 100; }).concat([ntop])) - 16;
    var maxY = yL + 128 + 15 * plan.not.length + 4;
    var W = xL + 340, H = maxY - minY;
    return '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 ' + minY + " " + W + " " + H +
      '" style="min-width:' + Math.round(W * 0.95) + 'px" role="img" aria-label="bunker releases on a road, from ' +
      esc(releases[0].tag_name) + " to " + esc(releases[releases.length - 1].tag_name) +
      ', then what is planned next" font-family="Noto Sans, sans-serif">' +
      "<defs>" + DEFS + "</defs>" +
      '<rect y="' + minY + '" width="' + W + '" height="' + H + '" fill="#f4f1ea"/>' +
      '<g filter="url(#rm-rough)">' + shapes.join("") + "</g>" +
      '<g fill="#444" font-size="11.5" text-anchor="middle">' + texts.join("") + "</g></svg>";
  }

  function drawCards(releases) {
    return releases.slice().reverse().map(function (r, i) {
      var label = signLabel(r);
      var text = summary(r.body);
      return '<a class="rm-card' + (i === 0 ? " rm-latest" : "") + '" href="' + esc(r.html_url) + '">' +
        '<span class="rm-head"><strong>' + esc(r.tag_name) + "</strong>" +
        (label ? " " + esc(label) : "") + '<span class="rm-date">' + esc(fmtDate(r.published_at, true)) + "</span></span>" +
        (text ? "<span class=\"rm-text\">" + esc(text) + "</span>" : "") + "</a>";
    }).join("");
  }

  function list(el, attr) {
    return (el.getAttribute(attr) || "").split("|").filter(Boolean);
  }

  function render(el, all) {
    var releases = all.filter(function (r) {
      return !r.draft && !r.prerelease && STABLE.test(r.tag_name);
    }).sort(function (a, b) {
      return new Date(a.published_at) - new Date(b.published_at);
    });
    if (!releases.length) return;
    var plan = { next: list(el, "data-next"), later: list(el, "data-later"), not: list(el, "data-not") };
    el.innerHTML = '<div class="rm-scroll">' + drawRoad(releases, plan) + "</div>" +
      '<div class="rm-cards">' + drawCards(releases) + "</div>";
    var scroll = el.querySelector(".rm-scroll");
    scroll.scrollLeft = scroll.scrollWidth;
  }

  // The last good answer is kept across visits. A fresh one is used as is;
  // an old one is shown when GitHub cannot be reached (offline, or the
  // 60 requests an hour limit for anonymous API calls).
  function load(el) {
    var cached = null;
    try {
      cached = JSON.parse(localStorage.getItem(CACHE_KEY) || "null");
    } catch (e) { /* no storage: fetch instead */ }
    if (cached && Date.now() - cached.at < CACHE_MS) {
      render(el, cached.releases);
      return;
    }

    fetch(API, { headers: { Accept: "application/vnd.github+json" } })
      .then(function (res) {
        if (!res.ok) throw new Error("GitHub answered " + res.status);
        return res.json();
      })
      .then(function (all) {
        var slim = all.map(function (r) {
          return { tag_name: r.tag_name, name: r.name, body: r.body, html_url: r.html_url,
            published_at: r.published_at, draft: r.draft, prerelease: r.prerelease };
        });
        try { localStorage.setItem(CACHE_KEY, JSON.stringify({ at: Date.now(), releases: slim })); }
        catch (e) { /* storage full or off: fine */ }
        render(el, slim);
      })
      .catch(function () {
        // An old copy beats the plain fallback text.
        if (cached) render(el, cached.releases);
      });
  }

  document.addEventListener("DOMContentLoaded", function () {
    var el = document.getElementById("release-road");
    if (el) load(el);
  });
})();
