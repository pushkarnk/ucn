const test = require("node:test");
const assert = require("node:assert/strict");
const request = require("supertest");

const { app, formatGreeting } = require("../app");

test("returns service information", async () => {
  const response = await request(app).get("/").expect(200);
  assert.deepEqual(response.body, { status: "Hello, Ubuntu!", service: "node-sample" });
});

test("reports health", async () => {
  const response = await request(app).get("/health").expect(200);
  assert.deepEqual(response.body, { status: "healthy" });
});

test("greets a provided name", async () => {
  const response = await request(app).get("/api/greeting?name=ada").expect(200);
  assert.equal(response.body.content, "Hello, Ada!");
  assert.ok(response.body.id >= 1);
});

test("falls back to World for a blank name", async () => {
  const response = await request(app).get("/api/greeting?name=%20%20").expect(200);
  assert.equal(response.body.content, "Hello, World!");
});

test("formats the default greeting", () => {
  assert.equal(formatGreeting(), "Hello, World!");
});
