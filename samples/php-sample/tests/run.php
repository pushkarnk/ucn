<?php

declare(strict_types=1);

use Ramsey\Uuid\Uuid;

$vendorDir = getenv("COMPOSER_VENDOR_DIR") ?: dirname(__DIR__) . "/vendor";
require $vendorDir . "/autoload.php";
require_once dirname(__DIR__) . "/src/functions.php";

$tests = 0;
function check(bool $condition, string $message): void
{
    global $tests;
    $tests++;
    if (!$condition) {
        fwrite(STDERR, "FAIL: $message\n");
        exit(1);
    }
}

[$status, $root] = responseFor("/");
check($status === 200 && $root === ["status" => "Hello, Ubuntu!", "service" => "php-sample"], "service information");

[$status, $health] = responseFor("/health");
check($status === 200 && $health === ["status" => "healthy"], "health endpoint");

[$status, $greeting] = responseFor("/api/greeting", "ada");
check($status === 200 && $greeting["content"] === "Hello, Ada!" && Uuid::isValid($greeting["id"]), "named greeting");

$response = responseFor("/api/greeting", "  ");
check($response[1]["content"] === "Hello, World!", "blank greeting");

check(formatGreeting(null) === "Hello, World!", "default greeting");

echo "$tests tests passed\n";
