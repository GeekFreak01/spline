// Undo / redo. Each step stores a snapshot of one glyph or of the kerning.
const LIMIT = 300;
// About this many points in all snapshots together (~100 bytes each): a
// complex glyph with masters and a background is MBs per step.
const POINT_LIMIT = 1_500_000;

// Points in a snapshot: its outlines, the other masters, the background.
function weigh(s) {
  if (s.glyphSet) return (s.glyphSet.add || []).reduce((a, [, g]) => a + weigh(g), 1);
  // Kerning and groups: a copy of every pair, about as heavy as a point.
  if (s.kerning) return Object.values(s.kerning).reduce((a, r) => a + Object.keys(r).length, 1) + (s.groups ? Object.keys(s.groups).length : 0);
  let n = 0;
  const add = (cs) => { for (const c of cs || []) n += c.nodes?.length || 0; };
  add(s.contours);
  add(s.background);
  for (const l of Object.values(s.layers || {})) add(l.contours);
  return n + 1;
}
export const KERNING = '#kerning';
export const GROUPS = '#groups';
export const MANY = '#many'; // a step over several glyphs
export const GLYPHS = '#glyphs'; // glyphs deleted or brought back

// The rules that name glyphs, as deleting glyphs trims them.
const rulesSnap = (p) => structuredClone({ kerning: p.kerning || {}, contextual: p.contextual || [], ligatures: p.ligatures || [] });

// A locked glyph (extended mode) refuses every edit: each edit starts by
// recording the glyph here, so this one check covers them all. The app
// catches the error and says why nothing happened.
export class LockedError extends Error {
  constructor(name) { super(`glyph ${name} is locked`); this.glyph = name; }
}

export class History {
  // masterOf() names the master being edited: glyph and kerning steps
  // remember it, as they hold that master's outlines and kerning.
  constructor(masterOf = () => undefined) { this.undoStack = []; this.redoStack = []; this.masterOf = masterOf; }

  // The master the next undo (or redo) step was made in.
  undoMaster() { return this.undoStack.at(-1)?.master; }
  redoMaster() { return this.redoStack.at(-1)?.master; }

  clear() { this.undoStack = []; this.redoStack = []; }

  // Call right before changing a glyph. A letter built from parts (see
  // compose.js) that is edited by hand stops following its parts.
  push(glyph) {
    if (glyph.locked) throw new LockedError(glyph.name);
    this.#add(this.#mark(snap(glyph)));
    if (glyph.compose) { delete glyph.compose; glyph.composeOff = true; }
  }

  // Takes the glyph as it is now; the returned function makes that a step,
  // for an edit that may turn out to change nothing.
  before(glyph) {
    if (glyph.locked) throw new LockedError(glyph.name);
    const s = this.#mark(snap(glyph));
    return () => {
      this.#add(s);
      if (glyph.compose) { delete glyph.compose; glyph.composeOff = true; }
    };
  }

  // Everything pushed inside fn becomes one step: one Ctrl+Z undoes it all.
  group(fn) {
    if (this.#batch) return fn();
    this.#batch = [];
    try { return fn(); } finally {
      const many = this.#batch;
      this.#batch = null;
      if (many.length === 1) this.#add(many[0]);
      else if (many.length) this.#add(this.#mark({ many }));
    }
  }

  #batch = null;

  // Call right before changing kerning values.
  // Presses that follow each other quickly (arrow keys, ±10) make one step.
  pushKerning(project) {
    const last = this.undoStack.at(-1);
    const now = Date.now();
    if (!this.#batch && last?.kerning && !last.groups && !this.redoStack.length && last.master === this.masterOf() && now - this.#kernAt < 700) {
      this.#kernAt = now;
      return;
    }
    this.#kernAt = now;
    this.#add(this.#mark({ kerning: structuredClone(project.kerning || {}) }));
  }

  #kernAt = 0;

  // Call right before changing kerning groups or substitution rules
  // (renaming a group also renames its kerning keys, so the kerning is
  // kept too).
  pushGroups(project) { this.#add(groupsSnap(project)); }

  // Call right before deleting the glyphs named in names: undo brings them
  // back in their places, with the rules that used them.
  // Glyphs just added (by the agent): undo removes them again.
  pushAdded(project, names) {
    if (names.length) this.#add(this.#mark({ glyphSet: { drop: names }, rules: rulesSnap(project) }));
  }

  pushRemoval(project, names) {
    const add = project.glyphs.map((g, i) => [i, g]).filter(([, g]) => names.has(g.name)).map(([i, g]) => [i, structuredClone(g)]);
    if (add.length) this.#add(this.#mark({ glyphSet: { add }, rules: rulesSnap(project) }));
  }

  #mark(s) { s.master = this.masterOf(); return s; }

  #add(s) {
    if (this.#batch) {
      // One snapshot per glyph: the first one is how it was before.
      if (!s.name || !this.#batch.some((x) => x.name === s.name)) this.#batch.push(s);
      return;
    }
    s.weight = s.many ? s.many.reduce((a, x) => a + weigh(x), 0) : weigh(s);
    this.undoStack.push(s);
    let total = this.undoStack.reduce((a, x) => a + (x.weight || 1), 0);
    while (this.undoStack.length > 1 && (this.undoStack.length > LIMIT || total > POINT_LIMIT)) {
      total -= this.undoStack.shift().weight || 1;
    }
    this.redoStack = [];
  }

  // Returns the name of the restored glyph (or KERNING), or null.
  undo(project) { return this.#move(project, this.undoStack, this.redoStack); }
  redo(project) { return this.#move(project, this.redoStack, this.undoStack); }

  #move(project, from, to) {
    const s = from.pop();
    if (!s) return null;
    if (s.many) {
      const back = [];
      for (const x of [...s.many].reverse()) this.#restore(project, x, back);
      to.push({ many: back.reverse(), master: s.master, weight: s.weight });
      return MANY;
    }
    return this.#restore(project, s, to);
  }

  // Puts snapshot s back and pushes the state it replaces onto to.
  #restore(project, s, to) {
    if (s.glyphSet) {
      const rules = rulesSnap(project);
      if (s.glyphSet.add) {
        for (const [i, g] of s.glyphSet.add) project.glyphs.splice(Math.min(i, project.glyphs.length), 0, structuredClone(g));
        to.push(this.#mark({ glyphSet: { drop: s.glyphSet.add.map(([, g]) => g.name) }, rules }));
      } else {
        const drop = new Set(s.glyphSet.drop);
        const add = project.glyphs.map((g, i) => [i, g]).filter(([, g]) => drop.has(g.name)).map(([i, g]) => [i, structuredClone(g)]);
        project.glyphs = project.glyphs.filter((g) => !drop.has(g.name));
        to.push(this.#mark({ glyphSet: { add }, rules }));
      }
      Object.assign(project, structuredClone(s.rules));
      return GLYPHS;
    }
    if (s.groups) {
      to.push(groupsSnap(project));
      for (const g of project.glyphs) {
        const [l, r] = s.groups[g.name] || [];
        if (l) g.kernLeft = l; else delete g.kernLeft;
        if (r) g.kernRight = r; else delete g.kernRight;
      }
      project.kerning = structuredClone(s.kerning);
      project.contextual = structuredClone(s.contextual);
      project.ligatures = structuredClone(s.ligatures);
      return GROUPS;
    }
    if (s.kerning) {
      to.push(this.#mark({ kerning: structuredClone(project.kerning || {}) }));
      project.kerning = structuredClone(s.kerning);
      return KERNING;
    }
    const g = project.glyphs.find((x) => x.name === s.name);
    if (!g) return null;
    to.push(this.#mark(snap(g)));
    g.contours = structuredClone(s.contours);
    g.advance = s.advance;
    if (s.compose) g.compose = structuredClone(s.compose); else delete g.compose;
    if (s.composeOff) g.composeOff = true; else delete g.composeOff;
    if (s.anchors) g.anchors = structuredClone(s.anchors); else delete g.anchors;
    if (s.components) g.components = structuredClone(s.components); else delete g.components;
    if (s.background) g.background = structuredClone(s.background); else delete g.background;
    // Other masters' outlines: "edit all masters" changes them too.
    if (s.layers) g.layers = structuredClone(s.layers); else delete g.layers;
    return g.name;
  }
}

const groupsSnap = (p) => ({
  groups: Object.fromEntries(p.glyphs.map((g) => [g.name, [g.kernLeft || '', g.kernRight || '']])),
  kerning: structuredClone(p.kerning || {}),
  contextual: structuredClone(p.contextual || []),
  ligatures: structuredClone(p.ligatures || []),
});
const snap = (g) => ({
  name: g.name, advance: g.advance, contours: structuredClone(g.contours),
  compose: g.compose && structuredClone(g.compose), composeOff: !!g.composeOff,
  background: g.background && structuredClone(g.background),
  components: g.components && structuredClone(g.components),
  anchors: g.anchors && structuredClone(g.anchors),
  layers: g.layers && structuredClone(g.layers),
});
