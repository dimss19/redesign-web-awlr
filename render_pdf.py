# Render PDF ke gambar PNG (per halaman) dengan pymupdf.
# Usage: python render_pdf.py <file.pdf> [output_dir]
import sys
import pymupdf

if len(sys.argv) < 2:
    print("Usage: python render_pdf.py <file.pdf> [output_dir]")
    sys.exit(1)

pdf_path = sys.argv[1]
out_dir = sys.argv[2] if len(sys.argv) > 2 else "."

doc = pymupdf.open(pdf_path)
for i, page in enumerate(doc):
    pix = page.get_pixmap(matrix=pymupdf.Matrix(1.5, 1.5))  # 1.5x untuk lebih jelas
    pix.save(f"{out_dir}/page_{i + 1}.png")
print(f"OK: {len(doc)} halaman -> {out_dir}/page_*.png")
