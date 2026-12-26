const root = document.documentElement;
const $ = (s, el = document) => el.querySelector(s);
const $$ = (s, el = document) => [...el.querySelectorAll(s)];
const motion = root.classList.contains("motion");
const clamp = (v, a = 0, b = 1) => Math.min(b, Math.max(a, v));
const span = (p, a, b) => clamp((p - a) / (b - a));       // p 在 [a,b] 里走了多少
const ease = (t) => 1 - (1 - t) ** 3;
const inOut = (t) => (t < .5 ? 4 * t ** 3 : 1 - (-2 * t + 2) ** 3 / 2);

/* ---------- 标题按行拆开，逐行升起 ---------- */
for (const h of $$("[data-lines]")) {
  const lines = h.innerHTML.split(/<br\s*\/?>/);
  h.innerHTML = lines.map((l) => `<span class="ln"><span>${l}</span></span>`).join("");
  $$(".ln > span", h).forEach((s, i) => s.style.setProperty("--i", i));
}

/* ---------- 进入视野触发 ---------- */
function once(el, ratio, run, margin = "0px") {
  const io = new IntersectionObserver((es) => {
    if (!es.some((e) => e.isIntersecting)) return;
    io.disconnect();
    run();
  }, { threshold: ratio, rootMargin: margin });
  io.observe(el);
}
if (motion) {
  for (const list of $$(".details ul, .qa, .rel-history, .native dl")) [...list.children].forEach((el, i) => el.style.setProperty("--i", i % 3));
  const reveal = (el) => once(el, .05, () => el.classList.add("in"), "0px 0px -12% 0px");
  $$("[data-r], .native dl").forEach(reveal);
  $$("[data-lines]").forEach((h) => { if (!h.closest(".hero")) reveal(h); });
}

/* ---------- 平台切换 ---------- */
const tabs = $$('.tabs [role="tab"]');
const bar = $(".tabs");
const chaps = $(".chaps");
const story = $(".story");
const pill = document.createElement("span");
pill.className = "pill";
bar.prepend(pill);
let step = 0;
function movePill() {
  const t = tabs[step];
  pill.style.setProperty("--l", `${t.offsetLeft}px`);
  pill.style.setProperty("--r", `${t.offsetLeft + t.offsetWidth}px`);
}
function show(i) {
  if (i === step) return;
  chaps.classList.remove("fwd", "back");
  chaps.classList.add(i > step ? "fwd" : "back");
  step = i;
  tabs.forEach((t, n) => {
    t.setAttribute("aria-selected", n === i);
    t.tabIndex = n === i ? 0 : -1;
    document.getElementById(t.getAttribute("aria-controls")).classList.toggle("on", n === i);
  });
  movePill();
}
tabs.forEach((tab, i) => {
  tab.addEventListener("click", () => show(i));
  tab.addEventListener("keydown", (e) => {
    const n = { ArrowRight: i + 1, ArrowLeft: i - 1, Home: 0, End: tabs.length - 1 }[e.key];
    if (n === undefined) return;
    e.preventDefault();
    const to = (n + tabs.length) % tabs.length;
    show(to);
    tabs[to].focus();
  });
});
// 触屏左右滑也能切
let startX = 0, startY = 0;
chaps.addEventListener("touchstart", (e) => { startX = e.touches[0].clientX; startY = e.touches[0].clientY; }, { passive: true });
chaps.addEventListener("touchend", (e) => {
  const dx = e.changedTouches[0].clientX - startX, dy = e.changedTouches[0].clientY - startY;
  if (Math.abs(dx) < 48 || Math.abs(dx) < Math.abs(dy) * 1.5) return;
  show(clamp(step - Math.sign(dx), 0, tabs.length - 1));
}, { passive: true });
movePill();
new ResizeObserver(movePill).observe(bar);
document.fonts.ready.then(movePill);
// 提前取好后面几张，切换时不闪黑
for (const el of [story, $(".themes")]) once(el, 0, () => $$("img", el).forEach((img) => { img.loading = "eager"; }), "150% 0px");

/* ---------- 滚动驱动 ---------- */
const nav = $(".nav"), read = $(".read");
const links = $$(".nav .opt").map((a) => [a, $(a.hash)]);
const darks = $$("[data-dark]");
const hero = $(".hero"), ink = $(".ink"), pitch = $(".pitch"), layer = $(".layer"), cue = $(".cue");
const merge = $(".merge"), lines = $$(".lines p"), flies = $$(".fly"), one = $(".one");
const themes = $(".themes"), day = $(".day");
const pipe = $(".pipe");
const floats = $$("[data-speed]");
const final = $(".final");
// 各个图标的起点（屏宽、屏高比例）、转角、远近
const spots = [[-.34, -.26, -14, 1.08], [.34, -.26, 10, .88], [-.35, .26, 9, .94], [.34, .26, -11, 1.12], [0, -.36, 6, .96], [0, .37, -7, 1]];
const menu = $(".menu"), toggle = $(".toggle"), totop = $(".totop");
let box = {}, w = 0, h = 0, narrow = false;
// 多合一的时间线：几句话依次出现 → 停一下 → 合成一个。滚到就自己放完。
// 手机一滑就是一屏：时间线短一些，滑动时跟着快进，离开这一屏前一定放完
let SAY = 1400, HOLD = 800, JOIN = 2200;

function measure() {
  w = innerWidth; h = innerHeight; narrow = w <= 860;
  [SAY, HOLD, JOIN] = narrow ? [900, 350, 1500] : [1400, 800, 2200];
  nav.style.setProperty("--mw", `${menu.scrollWidth || 560}px`);
  const at = (el) => { const r = el.getBoundingClientRect(); return { top: r.top + scrollY, height: r.height }; };
  box = { merge: at(merge), story: at(story).top, themes: at(themes), pipe: at(pipe), final: at(final), hero: at(hero),
    darks: darks.map(at), links: links.map(([, s]) => at(s)), page: document.documentElement.scrollHeight - h,
    floats: floats.map((el) => { const t = el.style.transform; el.style.transform = ""; const b = at(el); el.style.transform = t; return b; }) };
}
const through = (b, y) => clamp((y - b.top) / (b.height - h || 1));

let frame = 0;
const tick = () => { frame ||= requestAnimationFrame(() => { frame = 0; update(); }); };
let playing = 0, clock = 0, waiting = false;
const settled = () => scrollY > box.merge.top - h * .15;
function play() {
  const mine = playing = performance.now();
  let prev = mine;
  requestAnimationFrame(function step(t) {
    if (playing !== mine) return;
    clock += Math.max(0, t - prev);
    prev = t;
    if (narrow) clock = Math.max(clock, span(through(box.merge, scrollY), 0, .8) * (SAY + HOLD + JOIN));
    else if (scrollY > box.merge.top + 40 && clock > SAY) clock = Math.max(clock, SAY + HOLD);   // 已经往下走了就不等
    waiting = clock >= SAY + HOLD && clock < SAY + HOLD + 100 && !settled();   // 画面到位了再合成
    if (waiting) clock = SAY + HOLD;
    mergeScene(clamp((clock - SAY - HOLD) / JOIN), clamp(clock / SAY));
    if (!waiting && clock < SAY + HOLD + JOIN) requestAnimationFrame(step);
  });
}
function mergeScene(p, enter) {
  const join = inOut(span(p, .14, .62)), born = ease(span(p, .52, .72)), said = ease(span(p, .6, .78));
  const step = flies.length > 1 ? .6 / (flies.length - 1) : .2;
  flies.forEach((el, i) => {
    const [sx, sy, turn, depth] = spots[i % spots.length];
    const come = ease(span(enter, i * step, .4 + i * step));
    const x = sx * w * (narrow ? .9 : 1) * (1 - join);
    const ty = (sy * h + (1 - come) * h * .3 * depth) * (1 - join) - h * .06 * join;
    const s = depth * (.8 + come * .2) * (1 - join * .3);
    const mid = (flies.length - 1) / 2;
    el.style.transform = `translate3d(${x.toFixed(1)}px, ${ty.toFixed(1)}px, 0) rotate(${(turn * (1 - join) + (i - mid) * 8 * join * (1 - join)).toFixed(1)}deg) scale(${s.toFixed(3)})`;
    el.style.opacity = come * (1 - span(p, .56, .64));
  });
  lines.forEach((el, i) => {
    const last = el.classList.contains("last");
    const a = last ? said : ease(span(enter, i * step, .4 + i * step)), b = last ? 0 : span(p, .1 + i * .03, .26 + i * .03);
    el.style.opacity = a * (1 - b);
    el.style.transform = `translate3d(0, ${((1 - a) * 40 - b * 40).toFixed(1)}px, 0)`;
  });
  one.style.opacity = span(p, .54, .62);
  one.style.transform = `scale(${(.5 + born * .5).toFixed(3)})`;
}
let last = scrollY, turn = last, opened = 0;
let dayTimer = 0, dayAuto = false;
function setMenu(on) {
  if (on) opened = scrollY;
  nav.classList.toggle("open", on);
  toggle.setAttribute("aria-expanded", on);
  toggle.setAttribute("aria-label", on ? "收起导航" : "展开导航");
}
function update() {
  const y = scrollY;
  // 导航：吸顶、深浅、当前位置、阅读进度
  nav.classList.toggle("stuck", y > 24);
  // 往下滑收进右上角；往回滑一小段或回到顶部再展开
  if (y <= 120) { nav.classList.remove("compact"); turn = y; }
  else if (y > last) { turn = y; nav.classList.add("compact"); if (y - opened > 60) setMenu(false); }
  else if (turn - y > 140) nav.classList.remove("compact");
  if (Math.abs(y - opened) > 120) setMenu(false);
  last = y;
  // 手机屏幕窄，按钮只在往回滑或到底时出现，不挡正文
  totop.classList.toggle("on", y > h * .9 && (!narrow || !nav.classList.contains("compact") || y > box.page - 80));
  const line = y + 34;
  let dark = box.darks.some((b) => line >= b.top && line < b.top + b.height);
  const tp = motion ? through(box.themes, y) : 1;
  // 深浅两套：手机停在这一屏就自己换，不用算准滑多远；往回离开再重来
  if (motion && narrow) {
    if (y < box.themes.top - h * .3) { clearTimeout(dayTimer); dayTimer = 0; dayAuto = false; }
    else if (y < box.themes.top + box.themes.height) dayTimer ||= setTimeout(() => { dayAuto = true; tick(); }, 1300);
  }
  const isDay = tp > .3 || (narrow && dayAuto);
  if (line >= box.themes.top && line < box.themes.top + box.themes.height) dark = motion ? !isDay :line < box.themes.top + box.themes.height / 2;
  nav.classList.toggle("dark", dark);
  let here = -1;
  box.links.forEach((b, i) => { if (y + h * .4 >= b.top) here = i; });
  links.forEach(([a], i) => a.classList.toggle("here", i === here));
  read.style.transform = `scaleX(${clamp(y / box.page)})`;
  if (!motion) return;

  // 首屏视差：墨迹、播放键、文字三层不同速；窄屏时标志在上方，只向上走，不压文字
  if (y < box.hero.height) {
    if (y <= 0) {
      ink.style.transform = "";
      layer.removeAttribute("transform");
      pitch.style.transform = pitch.style.opacity = "";
      cue.style.opacity = "";
    } else {
      const k = narrow ? -.12 : .22;
      ink.style.transform = `translate3d(0, ${(y * k).toFixed(1)}px, 0) rotate(${(narrow ? 0 : y * .012).toFixed(2)}deg)`;
      layer.setAttribute("transform", `translate(0 ${(-y * (narrow ? .05 : .16)).toFixed(1)})`);
      pitch.style.transform = narrow ? "" : `translate3d(0, ${(y * .1).toFixed(1)}px, 0)`;
      pitch.style.opacity = narrow ? 1 - span(y, h * .5, h * .8) : "";   // 停在下一屏时，顶上不留半行字
      cue.style.opacity = 1 - span(y, 0, 160);
    }
  }

  // 到了就播，播就播完；离开往回滚再重来
  const seen = (top, at) => y + h * at >= top;
  if (!playing && seen(box.merge.top, .55)) play();
  else if (waiting && settled()) play();
  if (playing && !seen(box.merge.top, .95)) { playing = 0; clock = 0; waiting = false; mergeScene(0, 0); }
  chaps.classList.toggle("up", seen(box.story, .6));
  day.classList.toggle("on", isDay);
  if (seen(box.pipe.top, .72)) pipe.classList.add("on");
  if (seen(box.final.top, .5)) root.classList.add("ended");

  // 图片视差
  floats.forEach((el, i) => {
    const b = box.floats[i], mid = b.top + b.height / 2 - (y + h / 2);
    if (Math.abs(mid) < h * 1.4) el.style.transform = `translate3d(0, ${(-mid * el.dataset.speed).toFixed(1)}px, 0)`;
  });
}
addEventListener("scroll", tick, { passive: true });
new ResizeObserver(() => { measure(); if (syncIntro) syncIntro(); tick(); }).observe(document.body);
addEventListener("resize", () => { measure(); tick(); });
measure();
update();

/* ---------- 收起的导航：悬停、点按或键盘都能展开 ---------- */
const navBar = $(".nav nav");
navBar.addEventListener("pointerenter", (e) => { if (e.pointerType === "mouse" && w > 1000) setMenu(true); });
navBar.addEventListener("pointerleave", (e) => { if (e.pointerType === "mouse" && w > 1000) setMenu(false); });
toggle.addEventListener("click", () => {
  const on = !nav.classList.contains("open");
  setMenu(on);
  if (on) $("a", menu).focus({ preventScroll: true });
});
navBar.addEventListener("focusout", (e) => { if (!navBar.contains(e.relatedTarget)) setMenu(false); });
menu.addEventListener("click", (e) => { if (e.target.closest("a")) setMenu(false); });
addEventListener("keydown", (e) => {
  if (e.key !== "Escape" || !nav.classList.contains("open")) return;
  setMenu(false);
  toggle.focus({ preventScroll: true });
});
addEventListener("pointerdown", (e) => { if (!navBar.contains(e.target)) setMenu(false); });

/* ---------- 丝绸光：高光跟着指针走，停下就不再逐帧 ---------- */
const mark = $(".mark");
if (motion && matchMedia("(hover: hover) and (pointer: fine)").matches) {
  const glint = $(".glint");
  let x = 404, y = 351, tx = x, ty = y, raf = 0;
  const flow = () => {
    x += (tx - x) * .12;
    y += (ty - y) * .12;
    glint.setAttribute("transform", `translate(${x.toFixed(1)} ${y.toFixed(1)})`);
    raf = Math.abs(tx - x) + Math.abs(ty - y) > .5 ? requestAnimationFrame(flow) : 0;
  };
  hero.addEventListener("pointermove", (e) => {
    const m = ink.getScreenCTM();
    if (!m) return;
    const at = new DOMPoint(e.clientX, e.clientY).matrixTransform(m.inverse());
    tx = at.x; ty = at.y;
    mark.classList.add("lit");
    raf ||= requestAnimationFrame(flow);
  });
  hero.addEventListener("pointerleave", () => mark.classList.remove("lit"));
}

/* ---------- 开场 ---------- */
const title = $("h1");
$(".mark .pen").addEventListener("animationend", () => mark.classList.add("done"));
let syncIntro = null;
(() => {
  if (!root.classList.contains("opening")) { title.classList.add("in"); return; }
  const intro = $(".intro"), im = $(".intro-mark");
  mark.classList.add("done");
  scrollTo({ top: 0, behavior: "instant" });
  update();
  // 幕布上的白墨迹与首屏的黑墨迹重合，一起从屏幕中央移到首屏位置，幕布掀过处由白变黑
  let from = "";
  let opened = false;
  syncIntro = () => {
    if (opened) return;
    mark.style.transform = "";
    mark.style.transformOrigin = "";
    ink.style.transform = "";
    const to = ink.getBoundingClientRect();
    if (!to.width || !to.height) return;
    const vw = root.clientWidth || innerWidth;
    const vh = root.clientHeight || innerHeight;
    Object.assign(im.style, { left: `${to.left}px`, top: `${to.top}px`, width: `${to.width}px`, height: `${to.height}px` });
    const s = Math.min(vw * .56, vh * .62) / to.width;
    const dx = (vw - to.width * s) / 2 - to.left, dy = (vh - to.height * s) / 2 - to.top;
    from = `translate(${dx}px, ${dy}px) scale(${s})`;
    im.style.transform = from;
    mark.style.transformOrigin = "0 0";
    mark.style.transform = from;
  };
  syncIntro();
  intro.classList.add("ready");
  document.fonts.ready.then(syncIntro);

  const scrollKeys = new Set([" ", "PageDown", "PageUp", "ArrowDown", "ArrowUp", "Home", "End"]);
  const blockScroll = (e) => {
    if (e.type === "keydown") {
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      if (scrollKeys.has(e.key)) e.preventDefault();
    } else {
      e.preventDefault();
    }
    open(true);
  };
  const holdTop = () => {
    if (scrollY === 0) return;
    scrollTo({ top: 0, behavior: "instant" });
    open(true);
  };
  const onResize = () => syncIntro();
  const cleanup = () => {
    syncIntro = null;
    removeEventListener("wheel", blockScroll);
    removeEventListener("touchmove", blockScroll);
    removeEventListener("keydown", blockScroll);
    removeEventListener("scroll", holdTop);
    removeEventListener("resize", onResize);
  };

  const open = (fast) => {
    if (opened) return;
    syncIntro();
    opened = true;
    if (fast === true) {
      for (const el of $$(".pen, .play", im)) el.getAnimations().forEach((a) => a.finish());
    }
    const t = { duration: fast === true ? 450 : 1150, easing: "cubic-bezier(.76, 0, .18, 1)", fill: "forwards" };
    const anims = [
      im.animate([{ transform: from }, { transform: "none" }], t),
      mark.animate([{ transform: from }, { transform: "none" }], t),
      intro.animate([{ clipPath: "inset(0 0 0 0)" }, { clipPath: "inset(0 0 100% 0)" }], t),
    ];
    Promise.all(anims.map((a) => a.finished)).catch(() => {}).finally(() => {
      // 先清空内联 transform 再取消填充动画，避免取消瞬间回闪到 from
      mark.style.transform = "";
      mark.style.transformOrigin = "";
      anims[1].cancel();
      root.classList.add("opened");   // 首屏已由开场写好，不再重播
      root.classList.remove("opening");
      intro.remove();
      cleanup();
      measure();
      update();
    });
    setTimeout(() => title.classList.add("in"), t.duration * .45);
  };
  addEventListener("wheel", blockScroll, { passive: false });
  addEventListener("touchmove", blockScroll, { passive: false });
  addEventListener("keydown", blockScroll);
  addEventListener("scroll", holdTop, { passive: true });
  addEventListener("resize", onResize);
  intro.addEventListener("click", () => open(true));
  setTimeout(open, 1750);
})();

/* ---------- 老板键演示：第一次滚到时自己按一遍，之后交给访客 ---------- */
const key = $(".key"), desk = $(".desk");
let demo = [];
function press(away) {
  key.setAttribute("aria-pressed", away);
  desk.classList.toggle("away", away);
  $(".hint", key).textContent = away ? "再按一下，窗口回来" : "按下试试";
}
key.addEventListener("click", () => {
  demo.forEach(clearTimeout);
  const away = key.getAttribute("aria-pressed") !== "true";
  press(away);
  $('[role="status"]').textContent = away ? "窗口已收进托盘" : "窗口已恢复";
});
if (motion) once(desk, .7, () => {
  if (key.getAttribute("aria-pressed") === "true") return;
  demo = [setTimeout(press, 700, true), setTimeout(press, 2500, false)];
});

/* ---------- 复制校验值 ---------- */
const copy = $(".copy");
copy.addEventListener("click", async () => {
  const code = $("code[data-sha]");
  try {
    await navigator.clipboard.writeText(code.textContent);
    copy.textContent = "已复制";
  } catch {
    getSelection().selectAllChildren(code);
    copy.textContent = "已选中";
  }
  setTimeout(() => { copy.textContent = "复制"; }, 2000);
});

/* ---------- 主站同源提供 latest.json，发新版后页面自动跟上；取不到就保留页面里的版本 ---------- */
function parseReleaseBody(body) {
  const intro = [];
  const items = [];
  for (const raw of String(body || "").replace(/\r\n/g, "\n").split("\n")) {
    const line = raw.trim();
    if (!line || line.startsWith("#")) continue;
    if (/^[-*•]\s+/.test(line)) {
      const text = line.replace(/^[-*•]\s+/, "").trim();
      const m = text.match(/^\*\*([^*]+)\*\*\s*[：:。.—-]?\s*(.*)$/);
      if (m) {
        const lead = m[1].replace(/\[([^\]]+)\]\([^)]+\)/g, "$1").replace(/[`_*]/g, "").trim();
        const rest = m[2].trim();
        if (lead && rest) { items.push({ lead, text: rest }); continue; }
      }
      items.push({ lead: "", text });
    } else if (!items.length) {
      intro.push(line);
    }
  }
  return { intro: intro.join("\n").trim(), items };
}

function appendInlineMarkdown(parent, text) {
  const re = /\[([^\]]+)\]\((https:\/\/[^)\s]+)\)|`([^`]+)`/g;
  let last = 0, m;
  while ((m = re.exec(text))) {
    if (m.index > last) parent.append(text.slice(last, m.index).replace(/\*\*|__/g, ""));
    if (m[1] && m[2]) {
      const a = document.createElement("a");
      a.href = m[2];
      a.rel = "noopener";
      a.textContent = m[1];
      parent.append(a);
    } else if (m[3]) {
      const code = document.createElement("code");
      code.textContent = m[3];
      parent.append(code);
    }
    last = re.lastIndex;
  }
  if (last < text.length) parent.append(text.slice(last).replace(/\*\*|__/g, ""));
}

function renderReleaseItems(ul, items) {
  ul.replaceChildren();
  for (const item of items) {
    const li = document.createElement("li");
    if (item.lead) {
      const strong = document.createElement("strong");
      strong.textContent = item.lead;
      const sep = document.createElement("span");
      sep.className = "rel-sep";
      sep.textContent = "：";
      li.append(strong, sep);
    }
    appendInlineMarkdown(li, item.text);
    ul.append(li);
  }
}

function syncLatestChangelog(version, body) {
  const parsed = parseReleaseBody(body);
  if (!parsed.items.length && !parsed.intro) return;
  const verEl = $("[data-latest-ver]");
  const introEl = $("[data-latest-intro]");
  const listEl = $("[data-latest-list]");
  const historyEl = $("[data-history-list]");
  if (!verEl || !listEl) return;

  const prevVer = verEl.textContent.trim();
  if (prevVer && prevVer !== version && historyEl && !historyEl.querySelector(`[data-ver-entry="${CSS.escape(prevVer)}"]`)) {
    const det = document.createElement("details");
    det.className = "rel-old in";
    det.dataset.verEntry = prevVer;
    const sum = document.createElement("summary");
    const titleWrap = document.createElement("span");
    titleWrap.className = "rel-old-title";
    const vSpan = document.createElement("span");
    vSpan.className = "rel-ver";
    vSpan.textContent = `v${prevVer}`;
    titleWrap.append(vSpan);
    const leads = [...listEl.querySelectorAll("li > strong")].map((el) => el.textContent.trim()).filter(Boolean).slice(0, 4);
    if (leads.length) {
      const prev = document.createElement("span");
      prev.className = "rel-preview";
      prev.textContent = leads.join(" · ");
      titleWrap.append(prev);
    }
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("width", "20");
    svg.setAttribute("height", "20");
    svg.setAttribute("aria-hidden", "true");
    const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
    path.setAttribute("d", "M5 12h14M12 5v14");
    path.setAttribute("fill", "none");
    path.setAttribute("stroke", "currentColor");
    path.setAttribute("stroke-width", "2");
    path.setAttribute("stroke-linecap", "round");
    svg.append(path);
    sum.append(titleWrap, svg);

    const bodyDiv = document.createElement("div");
    bodyDiv.className = "rel-old-body";
    if (introEl && !introEl.hidden && introEl.textContent.trim()) {
      const p = document.createElement("p");
      p.className = "rel-intro";
      p.append(...[...introEl.childNodes].map((n) => n.cloneNode(true)));
      bodyDiv.append(p);
    }
    const oldList = document.createElement("ul");
    oldList.className = "rel-list";
    oldList.append(...[...listEl.childNodes].map((n) => n.cloneNode(true)));
    bodyDiv.append(oldList);
    det.append(sum, bodyDiv);
    historyEl.prepend(det);
  }

  verEl.textContent = version;
  if (introEl) {
    introEl.replaceChildren();
    if (parsed.intro) {
      appendInlineMarkdown(introEl, parsed.intro);
      introEl.hidden = false;
    } else {
      introEl.hidden = true;
    }
  }
  renderReleaseItems(listEl, parsed.items);
  foldChangelog();
  measure();
  tick();
}

/* ---------- 手机上更新记录先列几条，其余点开再看（只有窄屏样式会真的折叠） ---------- */
const folds = new Map();
function fold(list, keep, label) {
  if (!list) return;
  let more = folds.get(list);
  if (!more) {
    more = document.createElement("button");
    more.type = "button";
    more.className = "rel-more";
    more.addEventListener("click", () => {
      list.classList.remove("fold");
      more.hidden = true;
      const next = list.children[keep];
      (next.querySelector("summary") || Object.assign(next, { tabIndex: -1 })).focus({ preventScroll: true });
    });
    list.after(more);
    folds.set(list, more);
  }
  const rest = list.children.length - keep;
  list.classList.toggle("fold", rest > 1);
  more.hidden = rest <= 1;
  more.textContent = label(rest);
}
function foldChangelog() {
  fold($("[data-latest-list]"), 3, (n) => `展开其余 ${n} 条`);
  fold($("[data-history-list]"), 4, (n) => `更早的 ${n} 个版本`);
}
foldChangelog();

const osBtns = $$("[data-os-btn]");
const detectDefaultOS = () => {
  const plat = (navigator.userAgentData?.platform || navigator.platform || navigator.userAgent || "").toLowerCase();
  if (plat.includes("mac")) {
    const macBtn = osBtns.find((b) => b.dataset.osBtn === "mac-arm64" && b.dataset.sha);
    if (macBtn) return "mac-arm64";
  }
  return "win";
};
let activeOS = detectDefaultOS();

function applyOS(osKey, syncHero = false) {
  const btn = osBtns.find((b) => b.dataset.osBtn === osKey) || osBtns[0];
  if (!btn) return;
  activeOS = btn.dataset.osBtn;
  osBtns.forEach((b) => {
    const on = b === btn;
    b.classList.toggle("on", on);
    b.setAttribute("aria-selected", String(on));
  });
  const finalLink = $('[data-dl="final"]');
  const finalLabel = $("[data-final-dl-label]");
  const finalDesc = $("[data-final-desc]");
  const shaRow = $("[data-sha-row]");
  const shaEl = $("code[data-sha]");   // 平台按钮也带 data-sha、data-size，别改到它们的文字
  const macTip = $("[data-mac-tip]");
  if (finalLink && btn.dataset.url) finalLink.href = btn.dataset.url;
  if (finalLabel && btn.dataset.finalLabel) finalLabel.textContent = btn.dataset.finalLabel;
  if (finalDesc && btn.dataset.desc) finalDesc.textContent = btn.dataset.desc;
  if (shaRow && shaEl) {
    if (btn.dataset.sha) {
      shaEl.textContent = btn.dataset.sha;
      shaRow.hidden = false;
    } else {
      shaRow.hidden = true;
    }
  }
  if (macTip) macTip.hidden = !activeOS.startsWith("mac-");

  if (syncHero) {
    const heroLink = $('[data-dl="hero"]');
    const heroLabel = $("[data-hero-dl-label]");
    const heroSize = $("[data-hero-size]");
    const heroPlat = $("[data-hero-platform]");
    if (heroLink && btn.dataset.url) heroLink.href = btn.dataset.url;
    if (heroLabel && btn.dataset.heroLabel) heroLabel.textContent = btn.dataset.heroLabel;
    if (heroSize && btn.dataset.size) heroSize.textContent = btn.dataset.size;
    if (heroPlat && btn.dataset.shortDesc) heroPlat.textContent = btn.dataset.shortDesc;
    if (syncIntro) syncIntro();
  }
}

osBtns.forEach((b) => {
  b.addEventListener("click", () => applyOS(b.dataset.osBtn, false));
});
applyOS(activeOS, true);

(async () => {
  const get = async (url) => {
    const r = await fetch(url);
    if (!r.ok) throw new Error(url);
    return r;
  };
  try {
    const latest = await (await get("latest.json")).json();
    const version = latest.tag_name.replace(/^v/, "");
    if (!/^\d+\.\d+\.\d+$/.test(version)) return;
    const sums = await (await get(`releases/v${version}/SHA256SUMS.txt`)).text();
    const shaMap = new Map();
    for (const line of sums.split("\n")) {
      const parts = line.trim().split(/\s+/);
      if (parts.length >= 2 && /^[0-9a-f]{64}$/i.test(parts[0])) {
        shaMap.set(parts[parts.length - 1].replace(/^\*/, ""), parts[0].toLowerCase());
      }
    }
    const assetsByName = new Map((latest.assets || []).map((a) => [a.name, a]));
    const winName = `jvideo-setup-${version}-amd64.exe`;
    const winAsset = assetsByName.get(winName);
    const winSha = shaMap.get(winName);
    if (!winAsset || !winSha) return;

    const map = [
      ["win", winName],
      ["mac-arm64", `jvideo-${version}-arm64.dmg`],
      ["mac-amd64", `jvideo-${version}-amd64.dmg`],
    ];
    for (const [key, fname] of map) {
      const asset = assetsByName.get(fname);
      const sha = shaMap.get(fname);
      const btn = osBtns.find((b) => b.dataset.osBtn === key);
      if (btn && asset && sha) {
        btn.dataset.url = `https://download.imfourj.cn/jvideo/releases/v${version}/${fname}`;
        btn.dataset.size = `${Math.round(asset.size / 1e6)} MB`;
        btn.dataset.sha = sha;
      }
    }

    const fill = (sel, text) => $$(sel).forEach((el) => { el.textContent = text; });
    fill("[data-ver]", version);
    fill("[data-size]:not([data-os-btn])", `${Math.round(winAsset.size / 1e6)} MB`);
    if (version !== root.dataset.version) {
      syncLatestChangelog(version, latest.body);
      root.dataset.version = version;
    }
    applyOS(detectDefaultOS(), true);
  } catch { /* 保留现有版本 */ }
})();
