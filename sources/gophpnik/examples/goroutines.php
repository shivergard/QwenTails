<?php
import "go/strings";

function double_value($value) {
    return $value * 2;
}

$number = go_spawn("double_value", 21);
$greeting = go_spawn(function($name) {
    echo "Worker finished.\n";
    return strings::ToUpper("hello " . $name);
}, "world");

echo "Main script continues while workers run.\n";
echo go_await($number), "\n";
echo go_await($greeting), "\n";

print_r(get_all_functions("go_"));
help("go_spawn");
help("double_value");
help($greeting);
$description = help("explode", false);
echo $description;
