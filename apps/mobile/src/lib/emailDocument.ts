import { tidyBlockedImages } from "@postern/core";

import { t } from "./i18n";

/**
 * Wraps sanitized message HTML (already cleaned by the server's allow-list
 * sanitizer) in a document for the WebView:
 * - a CSP that forbids every script, form, frame and network fetch except
 *   images from `data:` and the app's own API (signed image links);
 * - mobile-friendly base styles (wide tables and images shrink to fit);
 * - pictures without a source (blocked) become a quiet box (`tidyBlockedImages`);
 * - the app injects a small script (not part of the page) that reports the
 *   content height and failed images, see `emailScript`.
 */

export type MailAppearance = "sheet" | "themed";

export interface EmailDocumentOptions {
  html: string;
  /**
   * "themed": mail that brings no background of its own follows the app theme
   * (transparent page, the app's text colour) in light and dark mode.
   * "sheet": designed mail keeps its own look on a white sheet.
   */
  appearance: MailAppearance;
  dark: boolean;
  textColor: string;
  linkColor: string;
  /** Origin images may be loaded from (the API the client talks to); null: `data:` only. */
  imageOrigin: string | null;
  fontScale: number;
  /** "inline": sized to its content inside the conversation. "full": its own zoomable screen. */
  mode: "inline" | "full";
}

export function emailDocument(opts: EmailDocumentOptions): string {
  const imgSrc = ["data:", ...(opts.imageOrigin ? [opts.imageOrigin] : [])].join(" ");
  const csp = [
    "default-src 'none'",
    `img-src ${imgSrc}`,
    "style-src 'unsafe-inline'",
    "font-src data:",
    "script-src 'none'",
    "form-action 'none'",
    "frame-src 'none'",
    "base-uri 'none'",
  ].join("; ");
  const themed = opts.appearance === "themed";
  const darkThemed = themed && opts.dark;
  const basePx = Math.round(16 * Math.min(Math.max(opts.fontScale, 0.85), 2));
  const viewport = opts.mode === "full" ? "width=device-width, initial-scale=1, minimum-scale=0.1, maximum-scale=8" : "width=device-width, initial-scale=1, maximum-scale=1";
  const page = themed
    ? `html,body{margin:0;padding:0;background:transparent!important;color:${opts.textColor};}`
    : "html,body{margin:0;padding:0;background:#FFFFFF;color:#111111;}";
  // In dark mode a "themed" mail has, by definition, white or no backgrounds (see
  // mailAppearance): those give way to the dark page. Text colours that would be too
  // dark to read on it are reset by the injected script (see emailScript); the rest stay.
  const darkFix = darkThemed ? `html,body{color:${opts.textColor}!important;}body *{background-color:transparent!important;}` : "";
  const link = themed ? opts.linkColor : "#1a5fd6";
  const padding = opts.mode === "full" ? "12px" : themed ? "2px 0 6px" : "12px";
  return `<!doctype html><html><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="${csp}">
<meta name="viewport" content="${viewport}">
<meta name="referrer" content="no-referrer">
<meta name="color-scheme" content="${darkThemed ? "dark" : "light"}">
<style>
${page}
body{font:-apple-system-body;font-family:-apple-system,system-ui,Roboto,"Helvetica Neue",Arial,sans-serif;font-size:${basePx}px;line-height:1.45;-webkit-text-size-adjust:100%;word-wrap:break-word;overflow-wrap:anywhere;padding:${padding};}
img{max-width:100%!important;height:auto!important;box-sizing:border-box;}
${PLACEHOLDER_CSS}
table{max-width:100%!important;}
td,th{word-break:normal;}
:where(th,thead td){overflow-wrap:break-word}
:where(th,thead td) :where(table,div,p,a){overflow-wrap:anywhere}
pre,code{white-space:pre-wrap;}
blockquote{margin:0 0 0 .6em;padding-left:.8em;border-left:3px solid ${themed ? "rgba(128,128,128,.45)" : "#d0d0d0"};color:inherit;}
${darkFix}
a{color:${link}${darkThemed ? "!important" : ""};}
.mc-text{font:inherit;margin:0;white-space:pre-wrap;}
</style></head><body><div id="mc-root">${tidyBlockedImages(opts.html, IMAGE_OFF)}</div></body></html>`;
}

/** What a picture that is not shown says (its description follows). */
const IMAGE_OFF = t("Image not loaded");

/**
 * A picture that is not shown (blocked, or it could not be loaded): a quiet box of its size with
 * its description, as in the web app, instead of WebKit's broken-image frame with a "?".
 */
const PLACEHOLDER_CSS =
  ".mc-img-off{display:inline-flex;align-items:center;justify-content:center;box-sizing:border-box;min-width:24px;min-height:24px;max-width:100%!important;" +
  "padding:2px 8px;overflow:hidden;vertical-align:middle;border-radius:6px;border:1px dashed rgba(128,128,128,.45);background:rgba(128,128,128,.07);" +
  "color:#8a8d96;font:500 12px/1.3 -apple-system,system-ui,Roboto,sans-serif;text-align:center;text-decoration:none;}";

/** Plain text as a document (only for texts too long for a native text view). */
export function textAsHtml(text: string): string {
  const escaped = text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
  const linked = escaped.replace(/\bhttps?:\/\/[^\s<>"']*[^\s<>"'.,;:!?)\]]/g, (url) => `<a href="${url}">${url}</a>`);
  return `<pre class="mc-text">${linked}</pre>`;
}

// ─────────────────────────────────────── does the mail bring its own look? ──

const PLAIN_BACKGROUNDS = /^(?:#fff(?:fff)?|white|transparent|none|inherit|initial|unset|window|rgba?\(\s*255\s*,\s*255\s*,\s*255\s*(?:,\s*[\d.]+\s*)?\)|rgba\([^)]*,\s*0(?:\.0+)?\s*\))$/i;
const WIDE_TABLE = /<table[^>]+width\s*=\s*["']?\d{3}/i;
/** How many background declarations are looked at before the mail counts as designed (keeps huge newsletters cheap). */
const MAX_DECLARATIONS = 400;

function isPlainBackground(value: string): boolean {
  const first = value.replace(/!important/i, "").trim().split(/\s+(?![^(]*\))/)[0] ?? "";
  return PLAIN_BACKGROUNDS.test(first);
}

/**
 * "themed" for mail that brings no background of its own (no background colour
 * or image other than white, no fixed-width layout table): it takes the app's
 * page colour, in dark mode too. Anything designed is a "sheet" and keeps its
 * look on white.
 */
export function mailAppearance(html: string): MailAppearance {
  if (WIDE_TABLE.test(html)) return "sheet";
  if (/\bbackground\s*=\s*["']?\s*\S/i.test(html) || /background(?:-image)?\s*:[^;"'}]*url\(/i.test(html)) return "sheet";
  let seen = 0;
  for (const m of html.matchAll(/\bbgcolor\s*=\s*["']?\s*([^"'\s>]+)/gi)) {
    if (++seen > MAX_DECLARATIONS || !isPlainBackground(m[1]!)) return "sheet";
  }
  for (const m of html.matchAll(/background(?:-color)?\s*:\s*([^;"'}]+)/gi)) {
    if (++seen > MAX_DECLARATIONS || !isPlainBackground(m[1]!)) return "sheet";
  }
  return "themed";
}

// ───────────────────────────────────────────────────────── image links ──

/** http://127.0.0.1:PORT/api/… — the in-app mail service; its port changes between launches. */
const LOOPBACK_API = /https?:\/\/(?:127\.0\.0\.1|localhost|\[::1\]):\d+\/api\//gi;
const IS_LOOPBACK = /^https?:\/\/(?:127\.0\.0\.1|localhost|\[::1\])(?::\d+)?$/i;

/** `https://host[:port]` of a base URL (without relying on `URL`, which React Native only half implements). */
export function originOf(baseUrl: string): string | null {
  return /^(https?:\/\/[^/?#]+)/i.exec(baseUrl)?.[1] ?? null;
}

/**
 * Message HTML refers to its images by signed links relative to the API
 * ("/api/v1/proxy/image?…", "/api/v1/attachments/…?exp=…&sig=…"). They need no
 * session, so the WebView can load them itself — progressively, off the JS
 * thread — once they are absolute. Bodies saved in an earlier session may still
 * carry the in-app service's previous port: those are pointed at the current one.
 */
export function absolutizeApiUrls(html: string, apiBase: string): string {
  const origin = originOf(apiBase);
  if (!origin) return html;
  let out = html.replace(/((?:\ssrc|\sbackground|\sposter)\s*=\s*["'])\/api\//gi, `$1${origin}/api/`).replace(/(url\(\s*["']?)\/api\//gi, `$1${origin}/api/`);
  if (IS_LOOPBACK.test(origin)) out = out.replace(LOOPBACK_API, `${origin}/api/`);
  return out;
}

// ───────────────────────────────────────────────────── injected script ──

/**
 * Dark mode, mail on the app's dark page: text whose own colour would not be
 * readable there (black, dark grey, navy…) takes the page's text colour; colours
 * with enough contrast (a red warning, a green price) stay. Links are coloured
 * by the stylesheet. Runs once over at most 4000 elements.
 */
const RELIGHT = `(function(){
    function lin(c){c=c/255;return c<=0.03928?c/12.92:Math.pow((c+0.055)/1.055,2.4);}
    var all=root.getElementsByTagName('*');
    var n=Math.min(all.length,4000);
    for(var k=0;k<n;k++){
      var el=all[k];
      if(el.tagName==='A')continue;
      var m=/rgba?\\((\\d+),\\s*(\\d+),\\s*(\\d+)/.exec(getComputedStyle(el).color||'');
      if(!m)continue;
      var L=0.2126*lin(+m[1])+0.7152*lin(+m[2])+0.0722*lin(+m[3]);
      if((L+0.05)/0.061<3)el.style.setProperty('color','inherit','important');
    }
  })();`;

/**
 * Injected by the app (not part of the page; page scripts are off and blocked
 * by the CSP). It
 * - shrinks fixed-width mail to the screen ("inline") or lets the viewport take
 *   the mail's width so it can be pinched ("full");
 * - reports the content height, coalesced: one message per layout change
 *   instead of one per loaded image;
 * - reports images that failed to load, so the app can fetch them itself
 *   (a server behind an access gateway does not let the WebView in), and
 *   offers `__mcImg(index, dataUri)` to put the result in place, or
 *   `__mcImgOff(index)` when the app could not get it either: the picture
 *   then becomes the same quiet box as a blocked one.
 */
export function emailScript(mode: "inline" | "full", opts: { relight?: boolean } = {}): string {
  return `(function(){
  var root=document.getElementById('mc-root');
  if(!root||window.__mcReady)return;
  window.__mcReady=true;
  var RN=window.ReactNativeWebView;
  function send(o){try{RN&&RN.postMessage(JSON.stringify(o));}catch(e){}}
  var inline=${mode === "inline" ? "true" : "false"};
  var last=-1,lastScale=-1,scale=1,timer=0;
  function fit(){
    var vw=document.documentElement.clientWidth||window.innerWidth;
    if(inline){
      root.style.zoom='';
      scale=1;
      // Against the room inside the page's margins: #mc-root clips what sticks out.
      var room=root.clientWidth||vw;
      var sw=root.scrollWidth;
      if(sw>room+1){scale=Math.max(0.4,room/sw);root.style.zoom=String(scale);}
    }else{
      var w=Math.max(root.scrollWidth,document.body.scrollWidth);
      var meta=document.querySelector('meta[name=viewport]');
      if(meta&&w>vw+4&&!window.__mcWide){window.__mcWide=true;meta.setAttribute('content','width='+w+', minimum-scale=0.1, maximum-scale=8');}
    }
  }
  function measure(){
    timer=0;
    fit();
    if(!inline)return;
    var cs=getComputedStyle(document.body);
    var h=Math.ceil(root.offsetTop+root.scrollHeight*scale+parseFloat(cs.paddingBottom||'0')+2);
    if(Math.abs(h-last)<1&&scale===lastScale)return;
    last=h;lastScale=scale;
    send({type:'height',height:h,scale:scale});
  }
  function schedule(){if(!timer)timer=setTimeout(measure,60);}
  function size(v){return /%$/.test(v)?v:parseFloat(v)+'px';}
  function off(img){
    var p=img.parentNode;
    if(!p)return;
    var w=img.getAttribute('width')||'',h=img.getAttribute('height')||'';
    if(parseFloat(w)<=2||parseFloat(h)<=2){p.removeChild(img);schedule();return;}
    var alt=(img.getAttribute('alt')||'').trim();
    var box=document.createElement('span');
    box.className='mc-img-off';
    box.setAttribute('role','img');
    box.setAttribute('aria-label',alt?${JSON.stringify(IMAGE_OFF)}+': '+alt:${JSON.stringify(IMAGE_OFF)});
    box.setAttribute('style',(parseFloat(w)?'width:'+size(w)+';':'')+(parseFloat(h)?'height:'+size(h)+';':'')+(img.getAttribute('style')||''));
    box.textContent=alt;
    p.replaceChild(box,img);
    schedule();
  }
  function failed(img,i){
    var s=img.currentSrc||img.src||'';
    if(!s||s.indexOf('data:')===0||img.__mcAsked){off(img);return;}
    img.__mcAsked=true;
    send({type:'image',index:i,src:s});
  }
  // Fixed at the start: indexes stay valid when a picture is replaced by its box.
  var imgs=Array.prototype.slice.call(document.images);
  for(var i=0;i<imgs.length;i++){(function(img,i){
    img.addEventListener('load',schedule);
    img.addEventListener('error',function(){failed(img,i);schedule();});
    if(img.complete&&img.naturalWidth===0&&img.getAttribute('src'))failed(img,i);
  })(imgs[i],i);}
  window.__mcImg=function(i,uri){var img=imgs[i];if(img){img.src=uri;}};
  window.__mcImgOff=function(i){var img=imgs[i];if(img)off(img);};
  ${opts.relight ? RELIGHT : ""}
  measure();
  window.addEventListener('load',schedule);
  window.addEventListener('resize',schedule);
  if(window.ResizeObserver){try{new ResizeObserver(schedule).observe(root);}catch(e){}}
  setTimeout(schedule,300);setTimeout(schedule,1500);
})();true;`;
}
