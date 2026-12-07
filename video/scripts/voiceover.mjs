import {KokoroTTS} from 'kokoro-js';
import fs from 'fs';
const out = process.argv[2]; const voice = process.argv[3] || 'af_heart';
const lines = [
  ['l1', 'Lost an order in the chat, again?'],
  ['l2', 'Renoxium. Let the work do itself.'],
  ['l3', 'Tell ChatGPT or Claude about your business. Renoxium builds your website. Check it, then press Publish.'],
  ['l4', 'Customers book on their own. It lands in your calendar, and you get a WhatsApp message.'],
  ['l5', 'Card payments, VAT invoices, and live delivery tracking for your customers.'],
  ['l6', 'On phone and desktop. Orders, payments, WhatsApp and VAT, all in one place.'],
  ['l7', 'Less admin. More business. Try a demo at renoxium dot com.'],
];
const tts = await KokoroTTS.from_pretrained('onnx-community/Kokoro-82M-v1.0-ONNX', {dtype: 'fp32', device: 'cpu'});
const dur = {};
for (const [id, text] of lines) {
  const a = await tts.generate(text, {voice, speed: 1.0});
  await a.save(`${out}/${id}.wav`);
  dur[id] = a.audio.length / a.sampling_rate;
}
fs.writeFileSync(`${out}/durations.json`, JSON.stringify(dur, null, 1));
console.log(dur);
