// Sets how long the site waits to receive a request, then starts Next's standalone server.
// Next builds its server with http.createServer and passes no limits, so the defaults are set here.
// The interval is short so a limit is applied within about 2 seconds.
const http = require("node:http");

const limits = {
  headersTimeout: 15000,
  requestTimeout: 30000,
  connectionsCheckingInterval: 2000,
};

// The site serves plain HTTP requests only, so upgrade listeners are dropped and upgrade requests
// are handled like any other request, under the same limits.
const createServer = http.createServer;
http.createServer = function (options, listener) {
  const server =
    typeof options === "function"
      ? createServer.call(this, { ...limits }, options)
      : createServer.call(this, { ...limits, ...options }, listener);
  const on = server.on;
  server.on = function (event, fn) {
    return event === "upgrade" ? this : on.call(this, event, fn);
  };
  return server;
};

require("./server.js");
