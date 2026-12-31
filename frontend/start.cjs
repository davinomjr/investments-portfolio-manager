// Sets how long a visitor may hold a connection open, then starts Next's standalone server.
// Next builds its server with http.createServer and passes no limits, so the defaults are set here.
// The checking interval is short because the default would let a slow connection stay open up to twice as long.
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
