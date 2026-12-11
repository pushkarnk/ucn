<?php

declare(strict_types=1);

$vendorDir = getenv("COMPOSER_VENDOR_DIR") ?: dirname(__DIR__) . "/vendor";
require $vendorDir . "/autoload.php";
require_once dirname(__DIR__) . "/src/functions.php";

$path = parse_url($_SERVER["REQUEST_URI"], PHP_URL_PATH);
[$status, $body] = responseFor($path, $_GET["name"] ?? null);

http_response_code($status);
header("Content-Type: application/json");
echo json_encode($body, JSON_UNESCAPED_SLASHES);
