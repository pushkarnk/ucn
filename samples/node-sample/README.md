# node-sample

A minimal **Express** web application using the Canonical **Node.js rock**, with
**Supertest** and the built-in Node.js test runner for HTTP endpoint tests.

## Layout

```
package.json        runtime and test dependencies
package-lock.json   locked dependency versions
app.js              Express routes
index.js            server entry point
test/app.test.js    HTTP endpoint tests
ucn.yaml            UCN build, run, watch, and test configuration
```

## Test

```bash
npm install
npm test
```

## Run

```bash
npm start             # override the port with: PORT=9090 npm start
```

Then call the API:

```bash
curl 'http://localhost:8080/api/greeting?name=ada'
# {"id":1,"content":"Hello, Ada!"}

curl 'http://localhost:8080/health'
# {"status":"healthy"}
```
