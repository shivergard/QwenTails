<?php
namespace Demo;

function factorial($n) {
    if ($n <= 1) return 1;
    return $n * factorial($n - 1);
}

$factor = 3;
$triple = function ($n) use ($factor) { return $n * $factor; };
$values = array('first' => 2, 'second' => 4, 'third' => 6);
foreach ($values as $name => $value) {
    printf("%s: %d\n", $name, $triple($value));
}
$sum = 0;
for ($i = 1; $i <= 5; $i++) $sum += $i;
echo 'sum=', $sum, "\n";
echo 'factorial(6)=', factorial(6), "\n";
echo json_encode(array_map($triple, array(1, 2, 3))), "\n";
