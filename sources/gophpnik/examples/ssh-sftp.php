<?php
import "go/golang.org/x/crypto/ssh";
import "go/github.com/pkg/sftp";

// Usage: php53 examples/ssh-sftp.php host:22 username /path/to/private-key
// The server must already have a trusted entry in ~/.ssh/known_hosts.
if ($argc < 4) { die("Usage: ssh-sftp.php host:22 username private-key\n"); }
$connection = ssh::Dial($argv[1], $argv[2], array(
    "private_key_file" => $argv[3],
    "timeout_ms" => 10000
));
$result = ssh::Exec($connection, "uname -a");
echo $result["stdout"], $result["stderr"], "Exit: ", $result["exit_status"], "\n";
$files = sftp::NewClient($connection);
print_r(sftp::ReadDir($files, "."));
// sftp::Download($files, "remote.bin", "local.bin");
// sftp::Upload($files, "local.bin", "remote-copy.bin");
sftp::Close($files);
ssh::Close($connection);
