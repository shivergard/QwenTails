<?php
$socket = websocket_accept();
while (($message = websocket_receive($socket)) !== false) {
    websocket_send($socket, $message["data"], $message["type"] == "binary");
}
websocket_close($socket);
