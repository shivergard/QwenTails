<?php
$channel = go_channel();
$task = go_spawn(function($channel) {
    go_channel_send($channel, array("message" => "Hello through a Go channel"));
    go_channel_close($channel);
}, $channel);
$message = go_channel_receive($channel, 5000);
if ($message["ok"]) { echo $message["value"]["message"], "\n"; }
go_await($task);
