// Brings each narration line to the same loudness (peak 0.92, gentle saturation) as 16-bit PCM.
const fs = require('fs');
const dir = process.argv[2];
for (const f of fs.readdirSync(dir).filter((n) => /^l\d+\.wav$/.test(n))) {
  const b = fs.readFileSync(`${dir}/${f}`);
  let i = 12, fmt, data;
  while (i < b.length) {
    const id = b.toString('ascii', i, i + 4), sz = b.readUInt32LE(i + 4);
    if (id === 'fmt ') fmt = b.subarray(i + 8, i + 8 + sz);
    if (id === 'data') data = b.subarray(i + 8, i + 8 + sz);
    i += 8 + sz + (sz & 1);
  }
  const tag = fmt.readUInt16LE(0), ch = fmt.readUInt16LE(2), sr = fmt.readUInt32LE(4);
  const n = tag === 3 ? data.length / 4 : data.length / 2;
  const x = new Float32Array(n);
  for (let k = 0; k < n; k++) x[k] = tag === 3 ? data.readFloatLE(k * 4) : data.readInt16LE(k * 2) / 32768;
  let pk = 0; for (const v of x) pk = Math.max(pk, Math.abs(v));
  const g = 0.92 / pk, out = Buffer.alloc(44 + n * 2);
  out.write('RIFF', 0); out.writeUInt32LE(36 + n * 2, 4); out.write('WAVEfmt ', 8);
  out.writeUInt32LE(16, 16); out.writeUInt16LE(1, 20); out.writeUInt16LE(ch, 22); out.writeUInt32LE(sr, 24);
  out.writeUInt32LE(sr * 2 * ch, 28); out.writeUInt16LE(2 * ch, 32); out.writeUInt16LE(16, 34);
  out.write('data', 36); out.writeUInt32LE(n * 2, 40);
  for (let k = 0; k < n; k++) out.writeInt16LE(Math.round(Math.tanh(x[k] * g * 1.3) / Math.tanh(1.3) * 32000), 44 + k * 2);
  fs.writeFileSync(`${dir}/${f}`, out);
}
