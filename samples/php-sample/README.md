# php-sample

A minimal PHP web application using **Ramsey UUID** and the Canonical **PHP rock**.
Tests use PHP's built-in assertions and run through Composer.

## Layout

```
composer.json       dependencies, autoloading, and test script
composer.lock       locked dependency versions
public/index.php    HTTP entry point
src/functions.php   routes and greeting helper
tests/run.php       endpoint tests
ucn.yaml            UCN build, run, watch, and test configuration
```

## Test

```bash
composer install
composer test
```

## Run

```bash
php -S 0.0.0.0:8080 -t public    # override the port with: PORT=9090 php -S 0.0.0.0:$PORT -t public
```

Then call the API:

```bash
curl 'http://localhost:8080/api/greeting?name=ada'
# {"id":"<uuid>","content":"Hello, Ada!"}

curl 'http://localhost:8080/health'
# {"status":"healthy"}
```
