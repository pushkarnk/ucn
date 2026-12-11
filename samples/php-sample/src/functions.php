<?php

declare(strict_types=1);

use Ramsey\Uuid\Uuid;

function responseFor(string $path, ?string $name = null): array
{
    return match ($path) {
        "/" => [200, ["status" => "Hello, Ubuntu!", "service" => "php-sample"]],
        "/health" => [200, ["status" => "healthy"]],
        "/api/greeting" => [200, [
            "id" => Uuid::uuid4()->toString(),
            "content" => formatGreeting($name),
        ]],
        default => [404, ["error" => "not found"]],
    };
}

function formatGreeting(?string $name): string
{
    $name = trim($name ?? "World");
    if ($name === "") {
        $name = "World";
    }
    return "Hello, " . ucfirst($name) . "!";
}
