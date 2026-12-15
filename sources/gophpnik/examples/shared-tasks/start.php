<?php
// This ID can be read by subsequent requests to the same server process.
$id = go_spawn_shared(function() {
    go_publish(array("progress" => 50));
    echo "Working...";
    // Put background work here.
    go_publish(array("progress" => 100));
    return "Finished";
});
header("Content-Type: text/plain");
echo $id;
