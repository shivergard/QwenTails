<?php
// php53 -S 127.0.0.1:8000 -t examples/public examples/router.php
if ($_SERVER["SCRIPT_NAME"] === "/style.css") {
    return false; // Let the built-in server serve the static asset.
}
header("Content-Type: application/json");
echo json_encode(array("route" => $_SERVER["REQUEST_URI"], "query" => $_GET));
