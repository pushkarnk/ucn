# ruby-sample

A minimal **Sinatra** web application using the Canonical **Ruby rock**, with
**RSpec** and **Rack::Test** as test-only dependencies.

## Layout

```
Gemfile              runtime and test dependencies
Gemfile.lock         locked dependency versions
app.rb               Sinatra routes
config.ru            Rack entry point
spec/app_spec.rb     HTTP endpoint tests
ucn.yaml             UCN build, run, watch, and test configuration
```

## Test

```bash
bundle install
bundle exec rspec
```

## Run

```bash
bundle exec rackup -s webrick -o 0.0.0.0 -p 8080
```

Then call the API:

```bash
curl 'http://localhost:8080/api/greeting?name=ada'
# {"id":1,"content":"Hello, Ada!"}

curl 'http://localhost:8080/health'
# {"status":"healthy"}
```
