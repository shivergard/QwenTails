<?php
import "go/strings";
header("Content-Type: application/json; charset=UTF-8");
$name = isset($_GET["name"]) ? $_GET["name"] : "world";
echo json_encode(array(
    "message" => strings::ToUpper("Hello, " . $name),
    "method" => $_SERVER["REQUEST_METHOD"],
    "runtime" => PHP_SAPI
));
