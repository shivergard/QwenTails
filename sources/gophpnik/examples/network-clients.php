<?php
// Run without external curl, ssh or sftp executables.
import "go/net/http";

$response = http::Get("https://example.com/", array("timeout_ms" => 10000));
echo "HTTP ", $response["status"], "\n", $response["body"];

// JSON POST:
// $response = http::Request("POST", "https://your-api.example/items", array(
//     "headers" => array("Content-Type" => "application/json"),
//     "body" => json_encode(array("name" => "example"))
// ));
// Stream a large download instead of buffering the body:
// http::Download("https://your-server.example/data.bin", "data.bin");
