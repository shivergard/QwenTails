<?php
// These imports are extensions provided by php53-go.
import "go/strings";
import "go/strconv";
import "go/crypto/sha256" as sha;
import "go/encoding/hex";
import "go/encoding/json";

function greet($name) {
    return strings::ToUpper("Hello, " . $name);
}
echo greet("Go"), "\n";

// Go's (value, error) returns become array(value, null|string).
$parsed = strconv::ParseInt("ff", 16, 64);
if ($parsed[1] === null) {
    echo "Number: ", $parsed[0], "\n";
} else {
    echo "Error: ", $parsed[1], "\n";
}

// []byte and [N]byte cross the bridge as PHP binary strings.
echo "SHA-256: ", hex::EncodeToString(sha::Sum256("abc")), "\n";

$encoded = json::Marshal(array("runtime" => "Go", "standalone" => true));
echo $encoded[0], "\n";
