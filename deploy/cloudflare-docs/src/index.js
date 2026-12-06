// The documentation at https://docs.posternmail.app, served from the site build (apps/site/dist,
// copied to ./dist by `npm run build`). The build keeps the docs under /docs/ and writes their
// links for this host, so here /x/ is docs/x/ of the build and everything else (/assets/,
// /fonts/, /theme.js, /llms.txt) comes from the build's root. The site's own pages
// (/download/, /privacy/) are on https://posternmail.app and redirect there.
const SITE = 'https://posternmail.app';

const strip = (path) => path.slice(5) || '/';

async function asset(env, url, path) {
  const res = await env.ASSETS.fetch(new Request(new URL(path + url.search, url), { method: 'GET' }));
  return res;
}

export default {
  async fetch(request, env) {
    if (request.method !== 'GET' && request.method !== 'HEAD') {
      return new Response('Method not allowed', { status: 405, headers: { allow: 'GET, HEAD' } });
    }
    const url = new URL(request.url);
    const path = url.pathname;

    // Links written for the old address (/docs/x/) or copied from the site.
    if (path === '/docs' || path.startsWith('/docs/')) {
      return Response.redirect(new URL(strip(path) + url.search, url).toString(), 301);
    }

    const docs = await asset(env, url, `/docs${path}`);
    if (docs.status !== 404) {
      // The asset handler adds the trailing slash (/docs/setup → /docs/setup/): drop the prefix.
      const loc = docs.headers.get('location');
      if (docs.status >= 300 && docs.status < 400 && loc) {
        const to = new URL(loc, url);
        if (to.origin === url.origin && (to.pathname === '/docs' || to.pathname.startsWith('/docs/'))) {
          return Response.redirect(new URL(strip(to.pathname) + to.search, url).toString(), docs.status === 301 ? 301 : 308);
        }
      }
      return docs;
    }

    const root = await asset(env, url, path);
    if (root.status === 404) {
      const page = await asset(env, url, '/404.html');
      return new Response(request.method === 'HEAD' ? null : page.body, { status: 404, headers: page.headers });
    }
    // A page of the site, not of the docs: it lives on the site's host.
    if ((root.headers.get('content-type') ?? '').startsWith('text/html')) {
      return Response.redirect(SITE + path + url.search, 301);
    }
    return root;
  },
};
