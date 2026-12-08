const SAMPLE_MS = 50;
const STEP_PX = 4;
const BAR_PX = 2;

// startWave draws the live level of a recording into its canvas, one bar per
// sample, the newest at the right edge, in the canvas's text color. It answers
// a handle whose stop ends the drawing and the audio graph, or null where the
// browser has no AudioContext and the trace stays blank.
export function startWave(canvas, stream) {
  if (!canvas || !window.AudioContext) return null;
  let wave;
  try {
    const audio = new AudioContext();
    const analyser = audio.createAnalyser();
    analyser.fftSize = 512;
    audio.createMediaStreamSource(stream).connect(analyser);
    wave = { audio, analyser, data: new Uint8Array(analyser.fftSize), levels: [], frame: 0, sampledAt: 0, stopped: false };
  } catch {
    return null;
  }
  const draw = () => {
    if (wave.stopped) return;
    const now = performance.now();
    if (now - wave.sampledAt >= SAMPLE_MS) {
      wave.sampledAt = now;
      wave.analyser.getByteTimeDomainData(wave.data);
      let sum = 0;
      for (const value of wave.data) {
        const offset = (value - 128) / 128;
        sum += offset * offset;
      }
      wave.levels.push(Math.min(1, Math.sqrt(sum / wave.data.length) * 3));
      paint(canvas, wave.levels);
    }
    wave.frame = window.requestAnimationFrame(draw);
  };
  wave.frame = window.requestAnimationFrame(draw);
  return {
    stop() {
      if (wave.stopped) return;
      wave.stopped = true;
      window.cancelAnimationFrame(wave.frame);
      wave.audio.close().catch(() => {});
    },
  };
}

function paint(canvas, levels) {
  const box = canvas.getBoundingClientRect();
  if (!box.width || !box.height) return;
  const scale = window.devicePixelRatio || 1;
  const width = Math.round(box.width * scale);
  const height = Math.round(box.height * scale);
  if (canvas.width !== width || canvas.height !== height) {
    canvas.width = width;
    canvas.height = height;
  }
  const step = STEP_PX * scale;
  const bar = BAR_PX * scale;
  const count = Math.floor(width / step);
  if (levels.length > count) levels.splice(0, levels.length - count);
  const context = canvas.getContext("2d");
  context.clearRect(0, 0, width, height);
  context.fillStyle = getComputedStyle(canvas).color;
  levels.forEach((level, index) => {
    const tall = Math.max(bar, level * height);
    const x = width - (levels.length - index) * step;
    context.fillRect(x, (height - tall) / 2, bar, tall);
  });
}
