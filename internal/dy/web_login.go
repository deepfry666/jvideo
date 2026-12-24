package dy

import (
	"encoding/json"
	"strconv"
)

// LoginURL shows the login prompt when a session is absent.
const LoginURL = "https://www.douyin.com/user/self"

// What Douyin's page shows its captcha and its second verification in, and
// vis, which tells whether an element shows.
const CaptchaFrameSelector = "iframe[src*='/verifycenter/captcha/']"
const CaptchaSelector = CaptchaFrameSelector + ", #vc_captcha_wrapper, .captcha_verify_container, .vc-captcha-verify-container, #secsdk-captcha-drag-wrapper"
const SecondVerifySelector = "#uc-second-verify *, .second-verify-mask, [class*='second_verify_mask'], [class*='face_auth_mask'], .vc-second-valid-container, .vc-second-valid-mask"
const VisibleJS = `
const vis = e => {
  if (!e) return false;
  const r = e.getBoundingClientRect();
  return r.width > 0 && r.height > 0 && getComputedStyle(e).visibility === "visible";
};`

// PassportVerifyJS invokes Douyin's bundled passport second-verification SDK
// (uc_account_verify) on a full Douyin page using the raw
// x-tt-verify-passport-decision header returned by the gateway. Douyin's global
// fetch/XHR verifyCenter hooks only handle bdturing/x-vc-bdturing-parameters
// captchas, while x-tt-verify-passport-decision is handled by Douyin's
// application-layer verification dispatcher in webpackChunkdouyin_web (#555).
// It returns { state: "passed" | "failed" | "unavailable" | "stalled", message?: string }.
//
// "stalled" is an overlay that did not show in passportOverlayMS. Douyin's SDK
// loads the overlay's script from the decision's url and settles only when the
// overlay reports back, so a script that fails to load leaves its promise
// pending for good (measured on www.douyin.com, 2026-12-24, #1360). An overlay
// that shows is waited for without a limit: the user is typing a code.
func PassportVerifyJS(decision string) string {
	return VisibleJS + `
const decision = ` + strconvQuote(decision) + `;
let parsed = null;
try { parsed = JSON.parse(decision); } catch (e) {}
if (!parsed || typeof parsed !== "object" || (!parsed.url && parsed.verify_from !== "verify_center")) {
  return { state: "unavailable", message: "missing verify url in passport decision" };
}
while (!(innerWidth > 0 && innerHeight > 0) || document.readyState !== "complete") {
  await new Promise(r => setTimeout(r, 100));
}
let wpReq = null;
const findHandlers = () => {
  if (!wpReq && Array.isArray(window.webpackChunkdouyin_web)) {
    try {
      window.webpackChunkdouyin_web.push([["__md_pv_" + Date.now() + "_" + Math.random()], {}, r => { wpReq = r; }]);
    } catch (e) {}
  }
  if (!wpReq || !wpReq.m) return null;
  let unifiedFn = null;
  let axiosMod = null;
  for (const [id, fn] of Object.entries(wpReq.m)) {
    let src = "";
    try { src = Function.prototype.toString.call(fn); } catch (e) { continue; }
    if (!src.includes("x-tt-verify-passport-decision")) continue;
    if (!unifiedFn && src.includes('"second_verify"') && src.includes("needRetry")) {
      try {
        const mod = wpReq(id);
        const cand = Object.values(mod || {}).find(v => typeof v === "function");
        if (cand) unifiedFn = cand;
      } catch (e) {}
    }
    if (!axiosMod && src.includes("/aweme/v1/web/comment/publish")) {
      try {
        const mod = wpReq(id);
        if (mod) axiosMod = mod;
      } catch (e) {}
    }
    if (unifiedFn) break;
  }
  if (!unifiedFn && !axiosMod) return null;
  return { unifiedFn, axiosMod };
};
const deadline = Date.now() + 15000;
let found = null;
while (Date.now() < deadline) {
  found = findHandlers();
  if (found) break;
  await new Promise(r => setTimeout(r, 200));
}
if (!found) {
  return { state: "unavailable", message: "passport verify handler not found" };
}
const before = new Set(document.body.children);
const overlayShows = () => [...document.querySelectorAll("` + CaptchaSelector + ", " + SecondVerifySelector + `")].some(vis)
  || [...document.body.children].some(e => !before.has(e) && /验证/.test(e.innerText || "") && [e, ...e.querySelectorAll("*")].some(vis));
const stalled = { state: "stalled", message: "passport verify overlay did not show" };
const orStalled = verifying => Promise.race([verifying, (async () => {
  const until = Date.now() + ` + strconv.Itoa(passportOverlayMS) + `;
  while (!overlayShows()) {
    if (Date.now() >= until) return stalled;
    await new Promise(r => setTimeout(r, 200));
  }
  return new Promise(() => {});
})()]);
if (found.unifiedFn) {
  try {
    const res = await orStalled(found.unifiedFn({
      verifyType: "second_verify",
      headers: { "x-tt-verify-passport-decision": decision },
    }));
    if (res === stalled) return stalled;
    if (res && res.success) return { state: "passed" };
    return { state: "failed", message: String((res && res.message) || "") };
  } catch (e) {
    return { state: "failed", message: String((e && e.message) || e || "") };
  }
}
const vals = Object.values(found.axiosMod || {});
const paths = vals.find(v => Array.isArray(v) && v.includes("/aweme/v1/web/comment/publish"));
const intercept = vals.find(v => typeof v === "function" && Function.prototype.toString.call(v).includes("x-tt-verify-passport-decision"));
if (!paths || !intercept) {
  return { state: "unavailable", message: "passport verify interceptor not found" };
}
let retried = false;
const fakeAxios = { request: async () => { retried = true; return { __mdRetried: true }; } };
const fakeResp = {
  config: { url: paths[0] },
  headers: { "x-tt-verify-passport-decision": decision },
};
try {
  const out = await orStalled(intercept(fakeAxios, fakeResp));
  if (out === stalled) return stalled;
  if (retried || (out && out.__mdRetried)) return { state: "passed" };
  return { state: "failed", message: "" };
} catch (e) {
  return { state: "failed", message: String((e && e.message) || e || "") };
}`
}

// passportOverlayMS is how long PassportVerifyJS waits for the overlay to show.
const passportOverlayMS = 15_000

func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
