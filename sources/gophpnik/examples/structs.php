<?php
import "go/image";

$point = image::Point(array("X" => 10, "Y" => 20));
$point->X = 30;
$moved = $point->Add(image::Pt(5, 2));
echo $moved->X, ":", $moved->Y, "\n";

$task = go_spawn(function($p) {
    $p->X = 99;
    return $p;
}, $point);
$result = go_await($task);
echo $point->X, ":", $result->X, "\n";
help($point);
