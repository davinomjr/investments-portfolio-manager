// Sets how long the site waits to receive a request, then starts Next's standalone server.
// Next builds its server with http.createServer and passes no limits, so the defaults are set here.
// The interval is short so a limit is applied within about 2 seconds.
const http = require("node:http");

const limits = {
  headersTimeout: 15000,
  requestTimeout: 30000,
  connectionsCheckingInterval: 2000,
};

const createServer = http.createServer;
http.createServer = function (options, listener) {
  if (typeof options === "function") {
    return createServer.call(this, { ...limits }, options);
  }
  return createServer.call(this, { ...limits, ...options }, listener);
};

require("./server.js");
