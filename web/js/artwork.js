const SVG_NS = "http://www.w3.org/2000/svg";

function s(tag, attrs = {}, ...children) {
  const node = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v == null || v === false) continue;
    node.setAttribute(k, String(v));
  }
  for (const child of children) {
    if (child == null || child === false) continue;
    node.appendChild(child instanceof Node ? child : document.createTextNode(String(child)));
  }
  return node;
}

function addGlowFilter(defs, id, stdDev = 4) {
  defs.appendChild(
    s("filter", { id, x: "-40%", y: "-40%", width: "180%", height: "180%" },
      s("feGaussianBlur", { stdDeviation: stdDev, result: "blur" }),
      s("feMerge", {},
        s("feMergeNode", { in: "blur" }),
        s("feMergeNode", { in: "SourceGraphic" }),
      ),
    ),
  );
}

function createBaseSvg(cls) {
  return s("svg", {
    viewBox: "0 0 360 210",
    preserveAspectRatio: "xMidYMid slice",
    class: `game-art__svg ${cls}`,
    "aria-hidden": "true",
    focusable: "false",
  });
}

function buildHigherLowerArt() {
  const svg = createBaseSvg("game-art__svg--hl");

  const defs = s("defs", {},
    s("linearGradient", { id: "hl-bg", x1: "0%", y1: "0%", x2: "0%", y2: "100%" },
      s("stop", { offset: "0%", "stop-color": "#140b2d" }),
      s("stop", { offset: "65%", "stop-color": "#1c0e3a" }),
      s("stop", { offset: "100%", "stop-color": "#110a24" }),
    ),
    s("radialGradient", { id: "hl-aura", cx: "50%", cy: "50%", r: "55%" },
      s("stop", { offset: "0%", "stop-color": "#e879f9", "stop-opacity": "0.35" }),
      s("stop", { offset: "50%", "stop-color": "#7c3aed", "stop-opacity": "0.14" }),
      s("stop", { offset: "100%", "stop-color": "#0d081d", "stop-opacity": "0" }),
    ),
    s("linearGradient", { id: "hl-up-fill", x1: "0%", y1: "0%", x2: "0%", y2: "100%" },
      s("stop", { offset: "0%", "stop-color": "#3b1e6d" }),
      s("stop", { offset: "100%", "stop-color": "#1d103b" }),
    ),
    s("linearGradient", { id: "hl-up-stroke", x1: "0%", y1: "0%", x2: "100%", y2: "100%" },
      s("stop", { offset: "0%", "stop-color": "#e9d5ff" }),
      s("stop", { offset: "45%", "stop-color": "#c084fc" }),
      s("stop", { offset: "100%", "stop-color": "#7c3aed" }),
    ),
    s("linearGradient", { id: "hl-dn-fill", x1: "0%", y1: "0%", x2: "0%", y2: "100%" },
      s("stop", { offset: "0%", "stop-color": "#4c1438" }),
      s("stop", { offset: "100%", "stop-color": "#260b22" }),
    ),
    s("linearGradient", { id: "hl-dn-stroke", x1: "0%", y1: "0%", x2: "100%", y2: "100%" },
      s("stop", { offset: "0%", "stop-color": "#fbcfe8" }),
      s("stop", { offset: "45%", "stop-color": "#f472b6" }),
      s("stop", { offset: "100%", "stop-color": "#db2777" }),
    ),
    s("linearGradient", { id: "hl-fade", x1: "0%", y1: "0%", x2: "0%", y2: "100%" },
      s("stop", { offset: "62%", "stop-color": "#120a24", "stop-opacity": "0" }),
      s("stop", { offset: "100%", "stop-color": "#120a24", "stop-opacity": "0.98" }),
    ),
    s("pattern", { id: "hl-grid", width: 24, height: 24, patternUnits: "userSpaceOnUse" },
      s("path", { d: "M 24 0 L 0 0 0 24", fill: "none", stroke: "#a855f7", "stroke-opacity": "0.14", "stroke-width": "1" }),
    ),
  );
  addGlowFilter(defs, "hl-glow", 4.5);
  addGlowFilter(defs, "hl-spark-glow", 3.5);
  svg.appendChild(defs);

  // Background + grid + glow
  svg.appendChild(s("rect", { width: 360, height: 210, fill: "url(#hl-bg)" }));
  svg.appendChild(s("rect", { width: 360, height: 210, fill: "url(#hl-grid)" }));
  svg.appendChild(s("rect", { width: 360, height: 210, fill: "url(#hl-aura)" }));

  // Subtle holographic analytics HUD widgets
  const hud = s("g", { opacity: "0.42" },
    // Top-left mini panel
    s("rect", { x: 18, y: 18, width: 78, height: 34, rx: 4, fill: "#1e1240", stroke: "#a855f7", "stroke-width": "1" }),
    s("line", { x1: 26, y1: 29, x2: 72, y2: 29, stroke: "#c084fc", "stroke-width": "2", "stroke-linecap": "round" }),
    s("line", { x1: 26, y1: 38, x2: 56, y2: 38, stroke: "#818cf8", "stroke-width": "2", "stroke-linecap": "round" }),
    // Top-right speedometer dial
    s("circle", { cx: 306, cy: 46, r: 22, fill: "#1d0f36", stroke: "#f472b6", "stroke-width": "1.5" }),
    s("path", { d: "M 290 54 A 18 18 0 1 1 322 54", fill: "none", stroke: "#e879f9", "stroke-width": "2", "stroke-dasharray": "3 3" }),
    s("line", { class: "art-hl-needle", x1: 306, y1: 46, x2: 318, y2: 35, stroke: "#f9a8d4", "stroke-width": "2.2", "stroke-linecap": "round" }),
    s("circle", { cx: 306, cy: 46, r: 3, fill: "#f9a8d4" }),
    // Bottom-left gauge
    s("circle", { cx: 52, cy: 162, r: 20, fill: "#1a0f35", stroke: "#a855f7", "stroke-width": "1.5" }),
    s("path", { d: "M 36 168 A 17 17 0 1 1 68 168", fill: "none", stroke: "#c084fc", "stroke-width": "2" }),
    s("line", { class: "art-hl-needle-slow", x1: 52, y1: 162, x2: 43, y2: 149, stroke: "#d8b4fe", "stroke-width": "2", "stroke-linecap": "round" }),
    s("circle", { cx: 52, cy: 162, r: 2.5, fill: "#e9d5ff" }),
    // Bottom-right bar chart
    s("rect", { class: "art-hl-bar art-hl-bar--1", x: 286, y: 158, width: 9, height: 22, rx: 1.5, fill: "#9333ea" }),
    s("rect", { class: "art-hl-bar art-hl-bar--2", x: 299, y: 148, width: 9, height: 32, rx: 1.5, fill: "#c084fc" }),
    s("rect", { class: "art-hl-bar art-hl-bar--3", x: 312, y: 138, width: 9, height: 42, rx: 1.5, fill: "#e879f9" }),
    s("rect", { class: "art-hl-bar art-hl-bar--4", x: 325, y: 126, width: 9, height: 54, rx: 1.5, fill: "#f472b6" }),
    // Diagonal slash laser
    s("line", { x1: 235, y1: 10, x2: 120, y2: 195, stroke: "#f0abfc", "stroke-opacity": "0.55", "stroke-width": "1.6" }),
  );
  svg.appendChild(hud);

  // Diagonal crossing flash lines behind arrows
  svg.appendChild(
    s("g", { filter: "url(#hl-glow)" },
      // Up arrow (left)
      s("g", { class: "art-hl-up" },
        s("polygon", {
          points: "120,30 166,78 140,78 140,152 100,152 100,78 74,78",
          fill: "url(#hl-up-fill)",
          stroke: "url(#hl-up-stroke)",
          "stroke-width": "4.5",
          "stroke-linejoin": "round",
        }),
        s("polygon", {
          points: "120,44 150,74 132,74 132,144 108,144 108,74 90,74",
          fill: "none",
          stroke: "#f3e8ff",
          "stroke-opacity": "0.55",
          "stroke-width": "1.5",
          "stroke-linejoin": "round",
        }),
      ),
      // Down arrow (right)
      s("g", { class: "art-hl-down" },
        s("polygon", {
          points: "240,164 194,116 220,116 220,42 260,42 260,116 286,116",
          fill: "url(#hl-dn-fill)",
          stroke: "url(#hl-dn-stroke)",
          "stroke-width": "4.5",
          "stroke-linejoin": "round",
        }),
        s("polygon", {
          points: "240,150 210,120 228,120 228,50 252,50 252,120 270,120",
          fill: "none",
          stroke: "#fce7f3",
          "stroke-opacity": "0.55",
          "stroke-width": "1.5",
          "stroke-linejoin": "round",
        }),
      ),
    ),
  );

  // Center electric X spark burst
  svg.appendChild(
    s("g", { class: "art-hl-spark", filter: "url(#hl-spark-glow)" },
      s("line", { x1: 158, y1: 68, x2: 202, y2: 126, stroke: "#f5d0fe", "stroke-width": "2.6", "stroke-linecap": "round" }),
      s("line", { x1: 204, y1: 72, x2: 156, y2: 122, stroke: "#f5d0fe", "stroke-width": "2.6", "stroke-linecap": "round" }),
      s("polygon", {
        points: "180,78 184,94 200,98 184,102 180,118 176,102 160,98 176,94",
        fill: "#ffffff",
      }),
      s("circle", { cx: 180, cy: 98, r: 6, fill: "#ffffff" }),
    ),
  );

  svg.appendChild(s("rect", { width: 360, height: 210, fill: "url(#hl-fade)" }));
  return svg;
}

function buildKrillionArt() {
  const svg = createBaseSvg("game-art__svg--kr");

  const defs = s("defs", {},
    s("linearGradient", { id: "kr-bg", x1: "0%", y1: "0%", x2: "0%", y2: "100%" },
      s("stop", { offset: "0%", "stop-color": "#0b2e44" }),
      s("stop", { offset: "45%", "stop-color": "#061e30" }),
      s("stop", { offset: "100%", "stop-color": "#04111c" }),
    ),
    s("radialGradient", { id: "kr-aura", cx: "50%", cy: "50%", r: "48%" },
      s("stop", { offset: "0%", "stop-color": "#22d3ee", "stop-opacity": "0.34" }),
      s("stop", { offset: "55%", "stop-color": "#0891b2", "stop-opacity": "0.1" }),
      s("stop", { offset: "100%", "stop-color": "#04111c", "stop-opacity": "0" }),
    ),
    s("linearGradient", { id: "kr-sweep", x1: "0%", y1: "0%", x2: "100%", y2: "100%" },
      s("stop", { offset: "0%", "stop-color": "#67e8f9", "stop-opacity": "0.52" }),
      s("stop", { offset: "100%", "stop-color": "#22d3ee", "stop-opacity": "0" }),
    ),
    s("linearGradient", { id: "kr-ray", x1: "0%", y1: "0%", x2: "0%", y2: "100%" },
      s("stop", { offset: "0%", "stop-color": "#7dd3fc", "stop-opacity": "0.2" }),
      s("stop", { offset: "100%", "stop-color": "#061e30", "stop-opacity": "0" }),
    ),
    s("linearGradient", { id: "kr-fade", x1: "0%", y1: "0%", x2: "0%", y2: "100%" },
      s("stop", { offset: "62%", "stop-color": "#071825", "stop-opacity": "0" }),
      s("stop", { offset: "100%", "stop-color": "#071825", "stop-opacity": "0.98" }),
    ),
  );
  addGlowFilter(defs, "kr-glow", 3.5);
  svg.appendChild(defs);

  svg.appendChild(s("rect", { width: 360, height: 210, fill: "url(#kr-bg)" }));

  // Underwater god-rays
  svg.appendChild(
    s("g", {},
      s("polygon", { points: "110,0 165,0 105,180 40,180", fill: "url(#kr-ray)" }),
      s("polygon", { points: "175,0 245,0 295,180 215,180", fill: "url(#kr-ray)" }),
      s("polygon", { points: "260,0 310,0 355,130 300,130", fill: "url(#kr-ray)" }),
    ),
  );
  svg.appendChild(s("rect", { width: 360, height: 210, fill: "url(#kr-aura)" }));

  // Deep-sea silhouette fish & jellyfish
  svg.appendChild(
    s("g", { class: "art-kr-creatures", opacity: "0.35", fill: "#0e4b64" },
      s("path", { d: "M 304 52 c 10 -6 22 -5 30 0 c 6 -5 10 -6 14 -6 c -3 4 -4 8 0 12 c -4 0 -8 -1 -14 -6 c -8 5 -20 6 -30 0 z" }),
      s("path", { d: "M 248 164 c 7 -4 15 -3 20 0 c 4 -3 7 -4 9 -4 c -2 3 -2 6 0 9 c -2 0 -5 -1 -9 -4 c -5 3 -13 4 -20 0 z" }),
      // Jellyfish
      s("g", { transform: "translate(38, 128)" },
        s("path", { d: "M -14 0 C -14 -16 14 -16 14 0 Z", fill: "#22d3ee", "fill-opacity": "0.28" }),
        s("path", { d: "M -9 0 Q -11 10 -7 18 M -3 0 Q -1 12 -5 22 M 3 0 Q 5 10 1 20 M 9 0 Q 11 9 7 17", stroke: "#67e8f9", "stroke-opacity": "0.3", fill: "none", "stroke-width": "1.4" }),
      ),
    ),
  );

  // Subtle bubbles
  svg.appendChild(
    s("g", { fill: "none", stroke: "#67e8f9", "stroke-opacity": "0.35", "stroke-width": "1.1" },
      s("circle", { cx: 64, cy: 52, r: 3.5 }),
      s("circle", { cx: 74, cy: 40, r: 2 }),
      s("circle", { cx: 288, cy: 112, r: 3 }),
      s("circle", { cx: 298, cy: 96, r: 1.8 }),
      s("circle", { cx: 108, cy: 156, r: 2.2 }),
    ),
  );

  // Expanding sonar side waves
  svg.appendChild(
    s("g", { filter: "url(#kr-glow)", fill: "none", stroke: "#22d3ee", "stroke-linecap": "round" },
      s("path", { class: "art-kr-wave art-kr-wave--1", d: "M 92 72 A 95 95 0 0 0 92 128", "stroke-width": "2.2", "stroke-opacity": "0.7" }),
      s("path", { class: "art-kr-wave art-kr-wave--2", d: "M 74 58 A 118 118 0 0 0 74 142", "stroke-width": "1.8", "stroke-opacity": "0.5" }),
      s("path", { class: "art-kr-wave art-kr-wave--3", d: "M 56 44 A 140 140 0 0 0 56 156", "stroke-width": "1.4", "stroke-opacity": "0.3" }),
      s("path", { class: "art-kr-wave art-kr-wave--1", d: "M 268 72 A 95 95 0 0 1 268 128", "stroke-width": "2.2", "stroke-opacity": "0.7" }),
      s("path", { class: "art-kr-wave art-kr-wave--2", d: "M 286 58 A 118 118 0 0 1 286 142", "stroke-width": "1.8", "stroke-opacity": "0.5" }),
      s("path", { class: "art-kr-wave art-kr-wave--3", d: "M 304 44 A 140 140 0 0 1 304 156", "stroke-width": "1.4", "stroke-opacity": "0.3" }),
    ),
  );

  // Center sonar radar scope
  const radar = s("g", { transform: "translate(180, 100)" },
    s("circle", { cx: 0, cy: 0, r: 72, fill: "#041624", "fill-opacity": "0.62", stroke: "#22d3ee", "stroke-width": "2.4", filter: "url(#kr-glow)" }),
    s("circle", { cx: 0, cy: 0, r: 54, fill: "none", stroke: "#22d3ee", "stroke-opacity": "0.45", "stroke-width": "1.2" }),
    s("circle", { cx: 0, cy: 0, r: 36, fill: "none", stroke: "#22d3ee", "stroke-opacity": "0.45", "stroke-width": "1.2" }),
    s("circle", { cx: 0, cy: 0, r: 18, fill: "none", stroke: "#22d3ee", "stroke-opacity": "0.5", "stroke-width": "1.2" }),
    s("line", { x1: -72, y1: 0, x2: 72, y2: 0, stroke: "#38bdf8", "stroke-opacity": "0.4", "stroke-width": "1.1" }),
    s("line", { x1: 0, y1: -72, x2: 0, y2: 72, stroke: "#38bdf8", "stroke-opacity": "0.4", "stroke-width": "1.1" }),
    // Expanding pulse ring
    s("circle", { class: "art-kr-ping", cx: 0, cy: 0, r: 52, fill: "none", stroke: "#a5f3fc", "stroke-width": "2" }),
    // Rotating sweep wedge
    s("g", { class: "art-kr-sweep" },
      s("path", { d: "M 0 0 L 0 -70 A 70 70 0 0 1 56 -42 Z", fill: "url(#kr-sweep)" }),
      s("line", { x1: 0, y1: 0, x2: 56, y2: -42, stroke: "#cffafe", "stroke-width": "2", filter: "url(#kr-glow)" }),
    ),
    // Blips
    s("circle", { class: "art-kr-blip", cx: 28, cy: -22, r: 3.4, fill: "#a5f3fc", filter: "url(#kr-glow)" }),
    s("circle", { class: "art-kr-blip art-kr-blip--2", cx: -32, cy: 26, r: 2.5, fill: "#67e8f9" }),
    s("circle", { cx: 0, cy: 0, r: 4, fill: "#cffafe", filter: "url(#kr-glow)" }),
  );
  svg.appendChild(radar);

  svg.appendChild(s("rect", { width: 360, height: 210, fill: "url(#kr-fade)" }));
  return svg;
}

function buildWordBombArt() {
  const svg = createBaseSvg("game-art__svg--wb");

  const defs = s("defs", {},
    s("radialGradient", { id: "wb-bg", cx: "50%", cy: "52%", r: "65%" },
      s("stop", { offset: "0%", "stop-color": "#c2410c" }),
      s("stop", { offset: "38%", "stop-color": "#6b1f0d" }),
      s("stop", { offset: "78%", "stop-color": "#2b0d09" }),
      s("stop", { offset: "100%", "stop-color": "#1a0806" }),
    ),
    s("radialGradient", { id: "wb-sphere", cx: "36%", cy: "30%", r: "68%" },
      s("stop", { offset: "0%", "stop-color": "#525866" }),
      s("stop", { offset: "34%", "stop-color": "#272b35" }),
      s("stop", { offset: "76%", "stop-color": "#11141c" }),
      s("stop", { offset: "100%", "stop-color": "#3d160c" }),
    ),
    s("linearGradient", { id: "wb-cap", x1: "0%", y1: "0%", x2: "100%", y2: "100%" },
      s("stop", { offset: "0%", "stop-color": "#64748b" }),
      s("stop", { offset: "50%", "stop-color": "#1e293b" }),
      s("stop", { offset: "100%", "stop-color": "#0f172a" }),
    ),
    s("linearGradient", { id: "wb-fade", x1: "0%", y1: "0%", x2: "0%", y2: "100%" },
      s("stop", { offset: "64%", "stop-color": "#1a0c08", "stop-opacity": "0" }),
      s("stop", { offset: "100%", "stop-color": "#1a0c08", "stop-opacity": "0.98" }),
    ),
    s("linearGradient", { id: "wb-steel", x1: "0%", y1: "0%", x2: "100%", y2: "100%" },
      s("stop", { offset: "0%", "stop-color": "#f8fafc" }),
      s("stop", { offset: "45%", "stop-color": "#94a3b8" }),
      s("stop", { offset: "100%", "stop-color": "#334155" }),
    ),
  );
  addGlowFilter(defs, "wb-glow", 5);
  svg.appendChild(defs);

  svg.appendChild(s("rect", { width: 360, height: 210, fill: "url(#wb-bg)" }));

  // Comic radial sunburst speed lines
  const rays = s("g", { class: "art-wb-rays", opacity: "0.35" });
  const cx = 180;
  const cy = 104;
  for (let i = 0; i < 16; i += 1) {
    const a1 = (i * Math.PI * 2) / 16;
    const a2 = a1 + 0.12;
    const x1 = cx + Math.cos(a1) * 230;
    const y1 = cy + Math.sin(a1) * 230;
    const x2 = cx + Math.cos(a2) * 230;
    const y2 = cy + Math.sin(a2) * 230;
    rays.appendChild(s("polygon", {
      points: `${cx},${cy} ${x1.toFixed(1)},${y1.toFixed(1)} ${x2.toFixed(1)},${y2.toFixed(1)}`,
      fill: i % 2 === 0 ? "#fb923c" : "#fbbf24",
    }));
  }
  svg.appendChild(rays);

  // Fuse & bomb body
  svg.appendChild(
    s("g", { class: "art-wb-bomb" },
      // Fuse cord
      s("path", {
        d: "M 188 48 C 204 20 232 24 246 42",
        fill: "none",
        stroke: "#fde68a",
        "stroke-width": "6",
        "stroke-linecap": "round",
      }),
      s("path", {
        d: "M 188 48 C 204 20 232 24 246 42",
        fill: "none",
        stroke: "#9a3412",
        "stroke-width": "2",
        "stroke-dasharray": "4 4",
        "stroke-linecap": "round",
      }),
      // Fuse cap collar
      s("g", { transform: "translate(178, 52) rotate(18)" },
        s("rect", { x: -16, y: -12, width: 32, height: 22, rx: 5, fill: "url(#wb-cap)", stroke: "#fb923c", "stroke-opacity": "0.55", "stroke-width": "1.6" }),
      ),
      // Glossy bomb sphere
      s("circle", { cx: 158, cy: 112, r: 54, fill: "url(#wb-sphere)", stroke: "#fb923c", "stroke-opacity": "0.55", "stroke-width": "2" }),
      // Specular crescent highlight
      s("path", { d: "M 122 86 A 42 42 0 0 1 154 68", fill: "none", stroke: "#f8fafc", "stroke-opacity": "0.6", "stroke-width": "6", "stroke-linecap": "round" }),
      s("circle", { cx: 116, cy: 96, r: 4, fill: "#ffffff", "fill-opacity": "0.6" }),
      // Warm orange bottom rim light
      s("path", { d: "M 120 144 A 49 49 0 0 0 198 140", fill: "none", stroke: "#f97316", "stroke-opacity": "0.6", "stroke-width": "3", "stroke-linecap": "round" }),
    ),
  );

  // Flickering spark burst at fuse tip
  svg.appendChild(
    s("g", { transform: "translate(248, 42)" },
      s("g", { class: "art-wb-spark", filter: "url(#wb-glow)" },
        s("polygon", {
          points: "0,-26 5,-9 22,-18 10,-2 26,6 8,8 14,24 0,11 -12,24 -8,7 -26,4 -10,-3 -20,-18 -4,-9",
          fill: "#f97316",
        }),
        s("polygon", {
          points: "0,-16 3,-5 13,-11 6,-1 16,4 5,5 8,15 0,7 -8,15 -5,5 -16,3 -6,-2 -12,-11 -3,-5",
          fill: "#fef08a",
        }),
        s("circle", { cx: 0, cy: 0, r: 5.5, fill: "#ffffff" }),
      ),
    ),
  );

  // Retro steel stopwatch
  svg.appendChild(
    s("g", { transform: "translate(212, 134)" },
      // Top crown + side buttons
      s("rect", { x: -6, y: -42, width: 12, height: 8, rx: 2, fill: "url(#wb-steel)" }),
      s("rect", { x: -11, y: -47, width: 22, height: 6, rx: 3, fill: "url(#wb-steel)" }),
      s("line", { x1: 22, y1: -28, x2: 29, y2: -35, stroke: "#cbd5e1", "stroke-width": "6", "stroke-linecap": "round" }),
      // Outer metallic case
      s("circle", { cx: 0, cy: 0, r: 34, fill: "url(#wb-steel)", stroke: "#475569", "stroke-width": "2" }),
      // Cream dial face
      s("circle", { cx: 0, cy: 0, r: 27, fill: "#fff7ed", stroke: "#94a3b8", "stroke-width": "1.2" }),
      // Danger red arc
      s("path", { d: "M 0 -22 A 22 22 0 0 1 19 -11", fill: "none", stroke: "#ef4444", "stroke-width": "4", "stroke-linecap": "round" }),
      // Tick marks
      s("line", { x1: 0, y1: -24, x2: 0, y2: -19, stroke: "#1e293b", "stroke-width": "2.2" }),
      s("line", { x1: 24, y1: 0, x2: 19, y2: 0, stroke: "#1e293b", "stroke-width": "2" }),
      s("line", { x1: 0, y1: 24, x2: 0, y2: 19, stroke: "#1e293b", "stroke-width": "2" }),
      s("line", { x1: -24, y1: 0, x2: -19, y2: 0, stroke: "#1e293b", "stroke-width": "2" }),
      // Ticking red hand
      s("g", { class: "art-wb-hand" },
        s("line", { x1: 0, y1: 3, x2: 12, y2: -16, stroke: "#dc2626", "stroke-width": "2.8", "stroke-linecap": "round" }),
      ),
      s("circle", { cx: 0, cy: 0, r: 3.5, fill: "#1e293b" }),
    ),
  );

  svg.appendChild(s("rect", { width: 360, height: 210, fill: "url(#wb-fade)" }));
  return svg;
}

function makeTile(x, y, fill, stroke, letter, idx) {
  return s("g", { transform: `translate(${x}, ${y})` },
    s("g", { class: `art-wl-tile art-wl-tile--${idx}` },
      // Soft outer rim / drop shadow
      s("rect", { x: -24, y: -22, width: 48, height: 50, rx: 8, fill: "#02120c", "fill-opacity": "0.55" }),
      // Tile bevel body
      s("rect", { x: -24, y: -26, width: 48, height: 48, rx: 8, fill, stroke, "stroke-width": "2.4" }),
      // Top inner glossy highlight
      s("rect", { x: -19, y: -22, width: 38, height: 14, rx: 5, fill: "#ffffff", "fill-opacity": "0.18" }),
      // Letter
      s("text", {
        x: 0,
        y: 8,
        "text-anchor": "middle",
        "font-family": "ui-sans-serif, system-ui, -apple-system, sans-serif",
        "font-weight": "900",
        "font-size": "28",
        fill: "#f8fafc",
      }, letter),
    ),
  );
}

function buildWordleArt() {
  const svg = createBaseSvg("game-art__svg--wl");

  const defs = s("defs", {},
    s("linearGradient", { id: "wl-bg", x1: "0%", y1: "0%", x2: "0%", y2: "100%" },
      s("stop", { offset: "0%", "stop-color": "#092b1f" }),
      s("stop", { offset: "55%", "stop-color": "#0c3525" }),
      s("stop", { offset: "100%", "stop-color": "#051912" }),
    ),
    s("radialGradient", { id: "wl-aura", cx: "50%", cy: "50%", r: "56%" },
      s("stop", { offset: "0%", "stop-color": "#34d399", "stop-opacity": "0.34" }),
      s("stop", { offset: "45%", "stop-color": "#facc15", "stop-opacity": "0.12" }),
      s("stop", { offset: "100%", "stop-color": "#051912", "stop-opacity": "0" }),
    ),
    s("linearGradient", { id: "wl-tile-green", x1: "0%", y1: "0%", x2: "0%", y2: "100%" },
      s("stop", { offset: "0%", "stop-color": "#4ade80" }),
      s("stop", { offset: "45%", "stop-color": "#22c55e" }),
      s("stop", { offset: "100%", "stop-color": "#15803d" }),
    ),
    s("linearGradient", { id: "wl-tile-gold", x1: "0%", y1: "0%", x2: "0%", y2: "100%" },
      s("stop", { offset: "0%", "stop-color": "#fde047" }),
      s("stop", { offset: "48%", "stop-color": "#eab308" }),
      s("stop", { offset: "100%", "stop-color": "#a16207" }),
    ),
    s("linearGradient", { id: "wl-tile-slate", x1: "0%", y1: "0%", x2: "0%", y2: "100%" },
      s("stop", { offset: "0%", "stop-color": "#64748b" }),
      s("stop", { offset: "50%", "stop-color": "#334155" }),
      s("stop", { offset: "100%", "stop-color": "#1e293b" }),
    ),
    s("linearGradient", { id: "wl-fade", x1: "0%", y1: "0%", x2: "0%", y2: "100%" },
      s("stop", { offset: "62%", "stop-color": "#071b14", "stop-opacity": "0" }),
      s("stop", { offset: "100%", "stop-color": "#071b14", "stop-opacity": "0.98" }),
    ),
  );
  addGlowFilter(defs, "wl-glow", 3);
  svg.appendChild(defs);

  svg.appendChild(s("rect", { width: 360, height: 210, fill: "url(#wl-bg)" }));
  svg.appendChild(s("rect", { width: 360, height: 210, fill: "url(#wl-aura)" }));

  // Perspective neon emerald floor grid
  const grid = s("g", { opacity: "0.42", stroke: "#34d399", "stroke-width": "1.1" });
  const lines = [
    [0, 128, 360, 128], [0, 148, 360, 148], [0, 172, 360, 172],
    [180, 108, 20, 210], [180, 108, 95, 210], [180, 108, 175, 210],
    [180, 108, 255, 210], [180, 108, 335, 210],
  ];
  for (const [x1, y1, x2, y2] of lines) {
    grid.appendChild(s("line", { x1, y1, x2, y2 }));
  }
  svg.appendChild(grid);

  // Subtle gold diagonal light rays & sparkles
  svg.appendChild(
    s("g", { filter: "url(#wl-glow)", opacity: "0.65" },
      s("line", { x1: 66, y1: 18, x2: 148, y2: 158, stroke: "#fde047", "stroke-width": "1.2", "stroke-opacity": "0.55" }),
      s("line", { x1: 292, y1: 24, x2: 216, y2: 150, stroke: "#86efac", "stroke-width": "1.4", "stroke-opacity": "0.6" }),
      s("polygon", { class: "art-wl-star", points: "114,38 117,46 125,49 117,52 114,60 111,52 103,49 111,46", fill: "#fef08a" }),
      s("polygon", { class: "art-wl-star art-wl-star--2", points: "262,140 264,146 270,148 264,150 262,156 260,150 254,148 260,146", fill: "#86efac" }),
      s("polygon", { class: "art-wl-star art-wl-star--3", points: "88,144 90,149 95,151 90,153 88,158 86,153 81,151 86,149", fill: "#fde047" }),
    ),
  );

  // Tilted 3D row of 5 tiles spelling "WORDS"
  const tiles = s("g", { transform: "translate(180, 96) rotate(-7)" },
    makeTile(-116, 0, "url(#wl-tile-green)", "#bbf7d0", "W", 1),
    makeTile(-58, 0, "url(#wl-tile-green)", "#bbf7d0", "O", 2),
    makeTile(0, 0, "url(#wl-tile-gold)", "#fef08a", "R", 3),
    makeTile(58, 0, "url(#wl-tile-gold)", "#fef08a", "D", 4),
    makeTile(116, 0, "url(#wl-tile-slate)", "#cbd5e1", "S", 5),
  );
  svg.appendChild(tiles);

  svg.appendChild(s("rect", { width: 360, height: 210, fill: "url(#wl-fade)" }));
  return svg;
}

function buildFallbackArt() {
  const svg = createBaseSvg("game-art__svg--default");
  const defs = s("defs", {},
    s("linearGradient", { id: "def-bg", x1: "0%", y1: "0%", x2: "100%", y2: "100%" },
      s("stop", { offset: "0%", "stop-color": "#0b1a33" }),
      s("stop", { offset: "100%", "stop-color": "#111827" }),
    ),
    s("pattern", { id: "def-grid", width: 22, height: 22, patternUnits: "userSpaceOnUse" },
      s("path", { d: "M 22 0 L 0 0 0 22", fill: "none", stroke: "#38bdf8", "stroke-opacity": "0.14", "stroke-width": "1" }),
    ),
  );
  svg.appendChild(defs);
  svg.appendChild(s("rect", { width: 360, height: 210, fill: "url(#def-bg)" }));
  svg.appendChild(s("rect", { width: 360, height: 210, fill: "url(#def-grid)" }));
  svg.appendChild(s("circle", { cx: 180, cy: 96, r: 44, fill: "none", stroke: "#38bdf8", "stroke-opacity": "0.45", "stroke-width": "2" }));
  return svg;
}

export function createGameArtwork(slug) {
  switch (slug) {
    case "higherlower":
      return buildHigherLowerArt();
    case "krillion":
      return buildKrillionArt();
    case "wordbomb":
      return buildWordBombArt();
    case "wordle":
      return buildWordleArt();
    default:
      return buildFallbackArt();
  }
}
