const express = require("express");

const app = express();
let greetingId = 0;

function formatGreeting(name) {
  const cleaned = (name || "World").trim() || "World";
  return `Hello, ${cleaned.charAt(0).toUpperCase()}${cleaned.slice(1).toLowerCase()}!`;
}

app.get("/", (_, response) => {
  response.json({ status: "Hello, Ubuntu!", service: "node-sample" });
});

app.get("/health", (_, response) => {
  response.json({ status: "healthy" });
});

app.get("/api/greeting", (request, response) => {
  greetingId += 1;
  response.json({ id: greetingId, content: formatGreeting(request.query.name) });
});

module.exports = { app, formatGreeting };
