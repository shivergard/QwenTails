<?php
$path = isset($argv[1]) ? $argv[1] : "example.db";
$db = bolt_open($path);
bolt_put($db, "users", "alice", json_encode(array("name" => "Alice")));
print_r(json_decode(bolt_get($db, "users", "alice"), true));
print_r(bolt_keys($db, "users"));
bolt_close($db);
