export const TEXT_LINE = 1.2;
export const TEXT_WEIGHT = 600;

const HEAD_LENGTH = 4.5;
const HEAD_HALF = 0.45;

function paintPen(ctx, { color, width, points }) {
  const [first] = points;
  if (points.length === 1) {
    ctx.fillStyle = color;
    ctx.beginPath();
    ctx.arc(first.x, first.y, width / 2, 0, Math.PI * 2);
    ctx.fill();
    return;
  }
  ctx.strokeStyle = color;
  ctx.lineWidth = width;
  ctx.lineCap = "round";
  ctx.lineJoin = "round";
  ctx.beginPath();
  ctx.moveTo(first.x, first.y);
  for (let i = 1; i < points.length - 1; i += 1) {
    const next = points[i + 1];
    ctx.quadraticCurveTo(points[i].x, points[i].y, (points[i].x + next.x) / 2, (points[i].y + next.y) / 2);
  }
  const last = points[points.length - 1];
  ctx.lineTo(last.x, last.y);
  ctx.stroke();
}

function paintArrow(ctx, { color, width, from, to }) {
  const far = Math.hypot(to.x - from.x, to.y - from.y);
  if (!far) return;
  const ux = (to.x - from.x) / far;
  const uy = (to.y - from.y) / far;
  const head = Math.min(width * HEAD_LENGTH, far);
  const half = head * HEAD_HALF;
  const neck = { x: to.x - ux * head, y: to.y - uy * head };
  ctx.strokeStyle = color;
  ctx.fillStyle = color;
  ctx.lineWidth = width;
  ctx.lineCap = "round";
  if (far > head) {
    ctx.beginPath();
    ctx.moveTo(from.x, from.y);
    ctx.lineTo(neck.x, neck.y);
    ctx.stroke();
  }
  ctx.beginPath();
  ctx.moveTo(to.x, to.y);
  ctx.lineTo(neck.x - uy * half, neck.y + ux * half);
  ctx.lineTo(neck.x + uy * half, neck.y - ux * half);
  ctx.closePath();
  ctx.fill();
}

function paintRect(ctx, { color, width, from, to }) {
  ctx.strokeStyle = color;
  ctx.lineWidth = width;
  ctx.lineJoin = "round";
  ctx.strokeRect(Math.min(from.x, to.x), Math.min(from.y, to.y), Math.abs(to.x - from.x), Math.abs(to.y - from.y));
}

// base is where the first line's baseline stood under the text's top while
// it was typed: the engine rounds a line's place, and a text placed by
// arithmetic would jump by a pixel.
function paintText(ctx, { color, size, x, y, base, lines, family }) {
  ctx.font = `${TEXT_WEIGHT} ${size}px ${family}`;
  ctx.fillStyle = color;
  ctx.textAlign = "left";
  ctx.textBaseline = "alphabetic";
  lines.forEach((text, i) => ctx.fillText(text, x, y + base + i * size * TEXT_LINE));
}

// The place in a text nearest a point, x and y from the text's top left
// corner, the text laid out the way paintText writes it.
export function caretIn(text, family, size, x, y) {
  const lines = text.split("\n");
  const row = Math.min(lines.length - 1, Math.max(0, Math.floor(y / (size * TEXT_LINE))));
  const ctx = document.createElement("canvas").getContext("2d");
  ctx.font = `${TEXT_WEIGHT} ${size}px ${family}`;
  let at = 0;
  let end = 0;
  let least = Infinity;
  for (const char of ["", ...lines[row]]) {
    end += char.length;
    const off = Math.abs(ctx.measureText(lines[row].slice(0, end)).width - x);
    if (off < least) {
      least = off;
      at = end;
    }
  }
  return lines.slice(0, row).reduce((sum, line) => sum + line.length + 1, 0) + at;
}

const PAINT = { pen: paintPen, arrow: paintArrow, rect: paintRect, text: paintText };

export function paintMark(ctx, mark) {
  PAINT[mark.kind]?.(ctx, mark);
}
