---
name: 3d-print-geometry
description: Engineering and DFM (Design for Manufacturing) rules for generating watertight, manifold, 3D-printable STL and multi-color 3MF geometry in ProjetoMaker.
---

# 3D Print Geometry & DFM Engineering Rules (ProjetoMaker)

Follow these rules whenever modifying vectorization, extrusion, lithophanes, mesh repair, DFM analysis, or STL/3MF export code:

## 1. Topology, Manifoldness & STL Export
- Prefer `manifold3d` (`CrossSection` + `Manifold.extrude` + boolean ops) for all 2D-to-3D CAD operations.
- Never rely on naive triangle fans or unvalidated polygon extrusions that fail on holes ("O", "A", "B") or nested islands.
- Before exporting binary STL (which quantizes coordinates to 32-bit `float32`), call `solid.simplify(0.015)` on unified `Manifold` solids to eliminate sub-0.015 mm micro-slivers that could collapse into degenerate edges on STL reload.
- Always validate `mesh.is_watertight` and ensure outward-facing normals (`volume > 0`).

## 2. Coordinate System & Print-Bed Orientation
- Image/SVG coordinates have `+Y` pointing downward; 3D/STL build plate coordinates have `+Y` pointing upward and `+Z` pointing up off the build plate.
- Always flip Y (`y_3d = -y_2d`) before extrusion so logos and text are NEVER mirrored (except in `mirrored_stamp`, which intentionally mirrors X via `CrossSection.mirror([1.0, 0.0])` so the physical stamp imprints right-reading).
- Place the bottom of every printable model cleanly at `z = 0.0` and center X/Y around `(0, 0)`.

## 3. FDM Nozzle, Layer & Clearance Calibration
- All parameters and outputs are strictly in **millimeters (mm)**.
- Default reference nozzle is `0.4 mm` (configurable `0.2` / `0.4` / `0.6` / `0.8 mm`) and standard layer height `0.20 mm`.
- **Minimum reliable wall thickness**: `>= 2 × nozzle_mm` (`0.8 mm` for a `0.4 mm` nozzle). Thin features below `1 × nozzle_mm` disappear in most slicers unless Arachne wall generation catches them.
- **Fit clearances** (when adding mechanical joints/lids): `0.15 mm` tight press-fit, `0.20–0.25 mm` sliding fit, `0.30 mm` loose clearance.

## 4. Mandatory DFM (Design for Manufacturing) Checks
Every generated STL/3MF MUST run through `dfm_analyzer.py` and surface honest metrics:
- **Watertight & Manifold**: fail if mesh is open or non-manifold.
- **Disconnected Islands & Floating Parts**: detect connected mesh bodies; flag any body with `min_z > 0.3 mm` as a floating island (critical failure) and warn when multiple separate bodies exist without a backing plate (e.g. detached letter dots).
- **Thin Walls**: for 2D CAD profiles, measure `CrossSection.offset(-nozzle_mm)` survival area ratio; warn if significant geometry is narrower than `2 × nozzle_mm`.
- **Overhangs (> 45° / > 60°)**: compute triangle area where `normal.z < -cos(45°)` excluding bed-contact triangles (`z <= 0.15 mm`); recommend supports when steep overhangs exceed safe thresholds.
- **Bed Adhesion Footprint**: measure contact surface area at `z <= 0.25 mm`; warn and suggest a Brim or Flat Pedestal if contact area is too small relative to part height.

## 5. Product-Specific Geometry Standards
- **Multi-Color AMS 3MF (`relief` & `flush_inlay`)**:
  - Export separate solid objects per color layer + base plate inside a single `<components>` parent assembly with `<m:basematerials>` hex colors.
  - Subtract inlay pockets from the base using `manifold3d` boolean difference so there are ZERO overlapping triangles.
  - Recommend inlay depth `>= 0.6–0.8 mm` (3–4 layers at `0.2 mm`) so dark base filament doesn't bleed through light inlaid colors.
- **Non-AMS Separate Press-Fit Inlay (Multi-Color Without AMS)**:
  - Preferred default for this user's non-AMS printer: export **one `.3mf`** in `stl/` containing separate top-level `<build><item>` objects placed **side-by-side at `z = 0`** with `<m:basematerials>` colors.
  - Carve recessed pocket in the base using **`offset(+0.25 mm)`** perimeter clearance (auto-clears both outer walls and inner letter pegs like `a`, `e`, `0`, `8`).
  - Add a **bottom lead-in chamfer** (`z = 0 .. 0.30 mm`, ~`0.18–0.22 mm` inset, guarded so thin strokes never vanish or float) on the separate insert pieces to eliminate FDM elephant's foot and guide insertion.
  - Match insert thickness to pocket depth (e.g., `1.6 mm`) for a completely flush flat top surface.
- **Cookie Cutter (`cookie_cutter`)**:
  - Place the wide handle flange (`3–5 mm` wide × `2.5–3.5 mm` tall) at `z = 0` so the cutter prints upside-down with **ZERO supports** and maximal bed adhesion.
  - Cutting blade thickness defaults to `0.8–1.0 mm` (2 crisp perimeters) with height `12–18 mm` and optional tapered cutting rim (`0.4–0.5 mm`).
  - Optional inner detail embosser sits recessed `2.5–3.5 mm` below the outer blade rim and connects to the outer handle via rigid crossbars at `z = 0`.
- **Mirrored Stamp (`mirrored_stamp`)**:
  - Mirror X (`CrossSection.mirror([1.0, 0.0])`) on logo/text layers.
  - Place stamp face pointing UP (`+Z`) on a solid backing (`>= 3.0 mm`) with raised relief `1.6–2.6 mm` so the stamping face prints crisply with zero supports.
- **Lithophane (`lithophane`)**:
  - Map inverted luminance (`dark = thick`, `light = thin`) linearly to `[min_thickness_mm, max_thickness_mm]`, defaulting to `0.8 mm .. 3.2 mm` calibrated for white PLA.
  - Build a strictly closed, watertight mesh with solid framing borders (`frame_mm`) for `flat`, self-standing `curved` arc (printed vertically for maximum Z/XY resolution), and `cylinder` (360° closed ring seam).
