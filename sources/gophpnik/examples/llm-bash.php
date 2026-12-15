<?php
// Start an LM Studio-compatible server and replace the model identifier.
$answer = llm_prompt("Explain Go channels in one sentence", array(
    "base_url" => "http://127.0.0.1:1234/v1",
    "model" => "your-model-identifier"
));
print_r($answer);

$task = go_spawn("bash_exec", "printf 'hello from Bash\n'");
$result = go_await($task);
echo $result["response"], "updated at (Unix ms): ", $result["updated_at"], "\n";
// ssh_exec($connection, "uname -a") returns the same command result fields.
