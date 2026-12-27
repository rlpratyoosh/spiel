const SVG_NS = "http://www.w3.org/2000/svg";

function makeSvg(viewBox, className = "ui-icon", size = 18) {
  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("viewBox", viewBox);
  svg.setAttribute("width", String(size));
  svg.setAttribute("height", String(size));
  svg.setAttribute("class", className);
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("focusable", "false");
  svg.setAttribute("fill", "none");
  svg.setAttribute("stroke", "currentColor");
  svg.setAttribute("stroke-width", "1.9");
  svg.setAttribute("stroke-linecap", "round");
  svg.setAttribute("stroke-linejoin", "round");
  return svg;
}

function add(parent, tag, attrs) {
  const el = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs)) {
    el.setAttribute(k, String(v));
  }
  parent.appendChild(el);
  return el;
}

export function iconUsers(size = 20, className = "ui-icon") {
  const svg = makeSvg("0 0 24 24", className, size);
  add(svg, "circle", { cx: 9, cy: 8, r: 3.2 });
  add(svg, "path", { d: "M3 19.5c0-3 2.7-5.2 6-5.2s6 2.2 6 5.2" });
  add(svg, "path", { d: "M15.6 5.6a3 3 0 0 1 0 5.6" });
  add(svg, "path", { d: "M17.5 14.6c2.2.7 3.5 2.4 3.5 4.9" });
  return svg;
}

export function iconUserPlus(size = 18, className = "ui-icon") {
  const svg = makeSvg("0 0 24 24", className, size);
  add(svg, "circle", { cx: 10, cy: 8, r: 3.4 });
  add(svg, "path", { d: "M3.5 19.5c0-3.2 2.9-5.4 6.5-5.4s6.5 2.2 6.5 5.4" });
  add(svg, "path", { d: "M19 8.5v5" });
  add(svg, "path", { d: "M16.5 11h5" });
  return svg;
}

export function iconKeypad(size = 18, className = "ui-icon") {
  const svg = makeSvg("0 0 24 24", className, size);
  svg.setAttribute("fill", "currentColor");
  svg.setAttribute("stroke", "none");
  const coords = [6, 12, 18];
  for (const cy of coords) {
    for (const cx of coords) {
      add(svg, "circle", { cx, cy, r: 1.75 });
    }
  }
  return svg;
}

export function iconVolumeOn(size = 18, className = "ui-icon") {
  const svg = makeSvg("0 0 24 24", className, size);
  add(svg, "path", { d: "M11 5L6.5 9H3v6h3.5L11 19V5z" });
  add(svg, "path", { d: "M15.2 8.8a4.6 4.6 0 0 1 0 6.4" });
  add(svg, "path", { d: "M18.2 6a8.6 8.6 0 0 1 0 12" });
  return svg;
}

export function iconVolumeOff(size = 18, className = "ui-icon") {
  const svg = makeSvg("0 0 24 24", className, size);
  add(svg, "path", { d: "M11 5L6.5 9H3v6h3.5L11 19V5z" });
  add(svg, "path", { d: "M21 9l-6 6" });
  add(svg, "path", { d: "M15 9l6 6" });
  return svg;
}

export function iconChevronRight(size = 14, className = "ui-icon") {
  const svg = makeSvg("0 0 24 24", className, size);
  svg.setAttribute("stroke-width", "2.2");
  add(svg, "path", { d: "M9 6l6 6-6 6" });
  return svg;
}

export function iconArrowLeft(size = 16, className = "ui-icon") {
  const svg = makeSvg("0 0 24 24", className, size);
  svg.setAttribute("stroke-width", "2.1");
  add(svg, "path", { d: "M15 6l-6 6 6 6" });
  return svg;
}

export function iconCopy(size = 15, className = "ui-icon") {
  const svg = makeSvg("0 0 24 24", className, size);
  add(svg, "rect", { x: 9, y: 9, width: 11, height: 11, rx: 2 });
  add(svg, "path", { d: "M5 15H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v1" });
  return svg;
}

export function iconBrandMark(size = 34, className = "topbar__logo-svg") {
  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("viewBox", "0 0 40 40");
  svg.setAttribute("width", String(size));
  svg.setAttribute("height", String(size));
  svg.setAttribute("class", className);
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("focusable", "false");

  const defs = add(svg, "defs", {});
  const grad = add(defs, "linearGradient", {
    id: "spiel-ring-grad",
    x1: "0%",
    y1: "0%",
    x2: "100%",
    y2: "100%",
  });
  add(grad, "stop", { offset: "0%", "stop-color": "#38bdf8" });
  add(grad, "stop", { offset: "55%", "stop-color": "#818cf8" });
  add(grad, "stop", { offset: "100%", "stop-color": "#c084fc" });

  add(svg, "circle", {
    cx: 20,
    cy: 20,
    r: 17.5,
    fill: "#071124",
    stroke: "url(#spiel-ring-grad)",
    "stroke-width": "2.6",
  });
  add(svg, "path", {
    d: "M24.8 14.3c-1.2-1.1-2.8-1.6-4.8-1.6-3.2 0-5.4 1.6-5.4 4.1 0 2.5 2 3.5 5.2 4.1 2.4.4 3.4.9 3.4 2 0 1.2-1.3 2-3.4 2-2 0-3.7-.7-5-1.9l-2 2.5c1.5 1.5 4 2.5 7 2.5 4 0 6.8-1.9 6.8-4.9 0-2.7-2-3.9-5.3-4.5-2.3-.4-3.3-.8-3.3-1.8 0-1 1-1.6 2.6-1.6 1.5 0 2.8.5 3.7 1.4l.5-2.3z",
    fill: "#e0f7ff",
  });

  return svg;
}
