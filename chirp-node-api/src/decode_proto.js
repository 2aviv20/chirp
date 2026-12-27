function readVarint(bytes, offset, end) {
  let value = 0;
  let shift = 1;
  let pos = offset;

  while (pos < end) {
    const b = bytes[pos++];
    value += (b & 0x7f) * shift;
    if ((b & 0x80) === 0) return { value, nextOffset: pos };
    shift *= 128;
    if (shift > Number.MAX_SAFE_INTEGER) {
      throw new Error("Varint exceeded JS safe integer range");
    }
  }
  throw new Error("Truncated varint");
}

export function decodeWithSchema(bytes, top, { PL, PT = 0 }) {
  const buf = bytes instanceof Uint8Array ? bytes : new Uint8Array(bytes);

  function decodeMessage(start, end, msgName) {
    const fields = PL?.[msgName] || {};
    const out = {};

    for (const key of Object.keys(fields)) {
      const [fieldName, typeCode] = fields[key];
      out[fieldName] = typeCode === "S" || typeCode.endsWith("*") ? [] : null;
    }

    let pos = start;
    while (pos < end) {
      const tagRes = readVarint(buf, pos, end);
      const tag = tagRes.value;
      pos = tagRes.nextOffset;

      const fieldNo = Math.floor(tag / 8);
      const wireType = tag % 8;
      const spec = fields[String(fieldNo)];

      let value;
      if (wireType === 0) {
        const vRes = readVarint(buf, pos, end);
        value = vRes.value;
        pos = vRes.nextOffset;
      } else if (wireType === 1) {
        if (pos + 8 > end) throw new Error("Truncated fixed64");
        value = new DataView(buf.buffer, buf.byteOffset + pos, 8).getFloat64(0, true);
        pos += 8;
      } else if (wireType === 2) {
        const lenRes = readVarint(buf, pos, end);
        const len = lenRes.value;
        pos = lenRes.nextOffset;
        if (pos + len > end) throw new Error("Truncated length-delimited field");
        value = [pos, pos + len];
        pos += len;
      } else {
        throw new Error(`Unsupported wireType=${wireType} at offset=${pos}`);
      }

      if (!spec) continue;
      const [name, kind] = spec;
      const isRepeated = kind === "S" || kind.endsWith("*");

      if (wireType === 2) {
        if (kind.startsWith("M:")) {
          value = decodeMessage(value[0], value[1], kind.slice(2).replace(/\*$/, ""));
        } else {
          let str = "";
          for (let i = value[0]; i < value[1]; i++) str += String.fromCharCode(buf[i]);
          value = str;
        }
      } else if (kind === "t") {
        value = (value % 2 ? -(value + 1) / 2 : value / 2) + PT;
      }

      if (isRepeated) out[name].push(value);
      else out[name] = value;
    }

    return out;
  }

  return decodeMessage(0, buf.length, top);
}