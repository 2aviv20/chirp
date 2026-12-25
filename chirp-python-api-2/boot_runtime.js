const fs = require("fs");
const input = JSON.parse(fs.readFileSync(0, "utf8"));
const script = (0, eval)(input.script);
let result;
switch (input.operation) {
  case "edge": result = script.edge; break;
  case "pow": result = script.pow(input.nonce, input.bits); break;
  case "proof": result = script.proof(input.nonce, input.pow, input.device); break;
  case "sign": result = script.sign(input.method, input.path, input.timestamp, input.sequence, input.token); break;
  case "decode": result = script.decode(Buffer.from(input.data, "base64"), input.messageType); break;
  default: throw new Error(`Unsupported operation: ${input.operation}`);
}
process.stdout.write(JSON.stringify(result));
