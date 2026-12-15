<?php
import "go/strings";

struct Person {
    string $Name;
    int $Age = 20;

    function __construct($name) {
        $this->Name = $name;
    }

    function greet($prefix = "Hello ") {
        return $prefix . strings::ToUpper($this->Name);
    }

    function birthday() {
        return ++$this->Age;
    }
}

$person = new Person("Alice");
echo $person->greet(), "\n";
echo $person->birthday(), "\n";

$task = go_spawn(array($person, "birthday"));
echo go_await($task), ":", $person->Age, "\n";
help($person);
