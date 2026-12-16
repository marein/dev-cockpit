// iOS refuses a canvas past 16.7 megapixels and caps the memory of all of
// them together, and an editor holds two of the picture's size.
const MAX_PIXELS = 8000000;
const JPEG_QUALITY = 0.92;
const SHRINK = 0.75;
const SMALLEST = 64;

export function makeCanvas(width, height) {
  const canvas = document.createElement("canvas");
  canvas.width = width;
  canvas.height = height;
  return canvas;
}

// Safari keeps a canvas's memory until it is sized to nothing, a dropped
// reference alone does not give it back.
export function freeCanvas(canvas) {
  if (!canvas) return;
  canvas.width = 0;
  canvas.height = 0;
}

function scaled(source, width, height) {
  const canvas = makeCanvas(width, height);
  const ctx = canvas.getContext("2d");
  ctx.imageSmoothingQuality = "high";
  ctx.drawImage(source, 0, 0, width, height);
  return canvas;
}

async function blobOf(source) {
  if (source instanceof Blob) return source;
  const response = await fetch(source);
  if (!response.ok) throw new Error("The picture could not be loaded.");
  return response.blob();
}

// loadPicture answers a picture, a blob or what a URL serves, as a canvas of
// at most pixels. It goes through an image element because that applies the
// Exif orientation itself, in every engine.
export async function loadPicture(source, pixels = MAX_PIXELS) {
  const address = URL.createObjectURL(await blobOf(source));
  const image = new Image();
  try {
    image.src = address;
    await image.decode();
    const { naturalWidth: width, naturalHeight: height } = image;
    if (!width || !height) throw new Error("The picture has no size.");
    const scale = Math.min(1, Math.sqrt(pixels / (width * height)));
    return scaled(image, Math.max(1, Math.round(width * scale)), Math.max(1, Math.round(height * scale)));
  } finally {
    URL.revokeObjectURL(address);
    image.removeAttribute("src");
  }
}

export async function thumbnail(source, edge) {
  const canvas = await loadPicture(source, edge * edge);
  try {
    return canvas.toDataURL();
  } finally {
    freeCanvas(canvas);
  }
}

function editedName(name, jpeg) {
  const dot = name.lastIndexOf(".");
  const stem = (dot > 0 ? name.slice(0, dot) : name).replace(/-edited(-\d+)?$/, "") || "picture";
  return `${stem}-edited${jpeg ? name.slice(dot) : ".png"}`;
}

function encode(canvas, type) {
  return new Promise((resolve) => canvas.toBlob(resolve, type, JPEG_QUALITY));
}

// A JPEG stays one, a photo as a PNG would be many times its size. Past
// maxBytes the picture shrinks until the file fits, the upload would refuse
// it otherwise.
export async function encodePicture(canvas, name, maxBytes) {
  const jpeg = /\.jpe?g$/i.test(name);
  const type = jpeg ? "image/jpeg" : "image/png";
  let source = canvas;
  try {
    for (;;) {
      const blob = await encode(source, type);
      if (!blob) throw new Error("The picture could not be encoded.");
      if (!maxBytes || blob.size <= maxBytes) return new File([blob], editedName(name, jpeg), { type });
      const width = Math.round(source.width * SHRINK);
      const height = Math.round(source.height * SHRINK);
      if (Math.min(width, height) < SMALLEST) throw new Error("The picture is too large.");
      const smaller = scaled(source, width, height);
      if (source !== canvas) freeCanvas(source);
      source = smaller;
    }
  } finally {
    if (source !== canvas) freeCanvas(source);
  }
}
