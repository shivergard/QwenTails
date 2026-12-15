<?php
// Run: php53 examples/read-lines.php /path/to/large.txt
if ($argc < 2) {
    die("Usage: php53 examples/read-lines.php FILE\n");
}
$f = fopen($argv[1], "rb");
if ($f === false) {
    die("Cannot open file\n");
}
$lines = 0;
$bytes = 0;
while (($line = fgets($f)) !== false) {
    // Process each line here without accumulating previous lines.
    $lines++;
    $bytes += strlen($line);
}
fclose($f);
echo $lines, " lines, ", $bytes, " bytes\n";
