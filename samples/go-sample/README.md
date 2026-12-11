# go-sample

A minimal Go web application using **Gorilla Mux** and the Canonical **Go rock**.
Tests use the standard library's `testing` and `httptest` packages.

## Layout

```
go.mod         module and dependency versions
go.sum         dependency checksums
app.go         routes and greeting helper
main.go        server entry point
app_test.go    HTTP endpoint tests
ucn.yaml       UCN build, run, watch, and test configuration
```

## Test

```bash
go test ./...
```

## Run

```bash
go run .              # override the port with: PORT=9090 go run .
```

Then call the API:

```bash
curl 'http://localhost:8080/api/greeting?name=ada'
# {"content":"Hello, Ada!","id":1}

curl 'http://localhost:8080/health'
# {"status":"healthy"}
```
