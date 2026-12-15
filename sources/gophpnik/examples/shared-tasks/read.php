<?php
header("Content-Type: application/json");
$task = go_task_read($_GET["id"]);
if ($task === false) {
    http_response_code(404);
    echo json_encode(array("error" => "Unknown or expired task"));
} else {
    echo json_encode($task);
}
