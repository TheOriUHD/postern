// The App Review demo Hub at https://postern-demo.theoriginuhd.de: one Cloudflare container
// (Dockerfile: the released Hub, devmail with made-up mail, demo-start.sh) behind this Worker.
// The container has no internet access: the demo mailboxes live inside it, and nobody who
// signs in can use the Hub to reach other servers. A cron request every 5 minutes keeps it
// warm, so a reviewer never waits for a cold start; a restart resets the demo.
import { Container, getContainer } from '@cloudflare/containers';

export class DemoHub extends Container {
  defaultPort = 8080;
  sleepAfter = '20m';
  enableInternet = false;

  constructor(ctx, env) {
    super(ctx, env);
    this.envVars = {
      DEMO_EMAIL: env.DEMO_EMAIL,
      DEMO_PASSWORD: env.DEMO_PASSWORD,
      POSTERN_PUBLIC_URL: env.PUBLIC_URL,
      POSTERN_TRUST_PROXY: 'true',
      POSTERN_TRUSTED_PROXIES: '0.0.0.0/0,::/0', // only this Worker can reach the container
      POSTERN_CLIENT_IP_HEADER: 'CF-Connecting-IP',
    };
  }
}

const demo = (env) => getContainer(env.DEMO_HUB, 'review');

export default {
  async fetch(request, env) {
    const hub = demo(env);
    // The first request after a (re)start waits while demo-start.sh fills the demo.
    await hub.startAndWaitForPorts({ ports: 8080, cancellationOptions: { portReadyTimeoutMS: 180_000 } });
    return hub.fetch(request);
  },

  async scheduled(_event, env, ctx) {
    ctx.waitUntil(
      (async () => {
        const hub = demo(env);
        await hub.startAndWaitForPorts({ ports: 8080, cancellationOptions: { portReadyTimeoutMS: 180_000 } });
        await hub.fetch(new Request(`${env.PUBLIC_URL}/api/v1/info`));
      })(),
    );
  },
};
