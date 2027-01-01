#!/usr/bin/env node
import { ResponseCache } from "./cache.js";

const [command, file] = process.argv.slice(2);
const commands = {
  list: (cache) => cache.list().join("\n"),
  stats: (cache) => {
    const { entries, hosts } = cache.stats();
    return [`${entries} entries`, ...Object.entries(hosts).map(([host, count]) => `${count}  ${host}`)].join("\n");
  },
};

if (!file || !Object.hasOwn(commands, command)) {
  console.error("usage: response-cache list|stats <file>");
  process.exitCode = 2;
} else {
  console.log(commands[command](new ResponseCache({ file })));
}
