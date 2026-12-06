// The relay Worker's entry point (the code is in relay.js: the runtime takes every named export of this module for
// an entry point, so only the handler is exported here).
import { handler } from './relay.js';

export default handler;
