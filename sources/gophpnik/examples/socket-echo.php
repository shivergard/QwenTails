<?php
import "go/net";

// A local echo server and client running within the same interpreter.
$listener = net::Listen("tcp", "127.0.0.1:0");
$address = net::Address($listener);
$worker = go_spawn(function ($listener) {
    $peer = socket_accept($listener);
    // TCP is a byte stream: do not assume one read contains a whole message.
    $message = "";
    while (strpos($message, "\n") === false) {
        $part = socket_read($peer, 4096);
        if ($part === "") { break; }
        $message .= $part;
    }
    socket_write($peer, $message);
    socket_close($peer);
}, $listener);
$client = net::Dial("tcp", $address["local"]);
net::Write($client, "Hello from GoPHPnik\n");
while (($part = net::Read($client, 4096)) !== "") { echo $part; }
net::Close($client);
go_await($worker);
net::Close($listener);
