package threemfparser

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// SlicerQualitySettings holds resolution & layer parameters
type SlicerQualitySettings struct {
	LayerHeight        string `json:"layer_height"`
	InitialLayerHeight string `json:"initial_layer_height"`
	LineWidth          string `json:"line_width"`
	SeamPosition       string `json:"seam_position"`
}

// SlicerStrengthSettings holds walls, shell and infill parameters
type SlicerStrengthSettings struct {
	WallLoops         string `json:"wall_loops"`
	TopShellLayers    string `json:"top_shell_layers"`
	BottomShellLayers string `json:"bottom_shell_layers"`
	InfillDensity     string `json:"infill_density"`
	InfillPattern     string `json:"infill_pattern"`
}

// SlicerSpeedSettings holds speed parameters in mm/s
type SlicerSpeedSettings struct {
	OuterWallSpeed    string `json:"outer_wall_speed"`
	InnerWallSpeed    string `json:"inner_wall_speed"`
	InfillSpeed       string `json:"infill_speed"`
	TravelSpeed       string `json:"travel_speed"`
	InitialLayerSpeed string `json:"initial_layer_speed"`
}

// SlicerSupportSettings holds overhang and tree support configuration
type SlicerSupportSettings struct {
	Enabled        bool   `json:"enabled"`
	SupportType    string `json:"support_type"`
	SupportStyle   string `json:"support_style"`
	ThresholdAngle string `json:"threshold_angle"`
}

// SlicerOtherSettings holds bed, nozzle and temperature parameters
type SlicerOtherSettings struct {
	BrimType          string `json:"brim_type"`
	NozzleTemperature string `json:"nozzle_temperature"`
	BedTemperature    string `json:"bed_temperature"`
	PrinterModel      string `json:"printer_model"`
	NozzleDiameter    string `json:"nozzle_diameter"`
}

// SlicerConfigDetails organizes the 5 fundamental slicer configuration tabs
type SlicerConfigDetails struct {
	Quality  SlicerQualitySettings  `json:"quality"`
	Strength SlicerStrengthSettings `json:"strength"`
	Speed    SlicerSpeedSettings    `json:"speed"`
	Support  SlicerSupportSettings  `json:"support"`
	Others   SlicerOtherSettings    `json:"others"`
}

// Parsed3MF holds technical 3D print data extracted from a sliced or raw .3mf package
type Parsed3MF struct {
	ProductWeightGrams float64             `json:"product_weight_grams"`
	SupportWeightGrams float64             `json:"support_weight_grams"`
	PrintMinutes       float64             `json:"print_minutes"`
	Dimensions         string              `json:"dimensions"`
	DimXMm             float64             `json:"dim_x_mm"`
	DimYMm             float64             `json:"dim_y_mm"`
	DimZMm             float64             `json:"dim_z_mm"`
	Material           string              `json:"material"`
	LayerHeight        string              `json:"layer_height"`
	InfillPercent      int                 `json:"infill_percent"`
	SlicerDetected     string              `json:"slicer_detected"`
	FileName           string              `json:"file_name"`
	ThumbnailBase64    string              `json:"thumbnail_base64,omitempty"`
	IsEstimated        bool                `json:"is_estimated"`
	EstimationSource   string              `json:"estimation_source,omitempty"`
	EstimationNote     string              `json:"estimation_note,omitempty"`
	MeshVolumeCm3      float64             `json:"mesh_volume_cm3,omitempty"`
	SurfaceAreaCm2     float64             `json:"surface_area_cm2,omitempty"`
	Settings           SlicerConfigDetails `json:"settings"`
	RawSettingsJSON    string              `json:"raw_settings_json,omitempty"`
}

// affine3D represents a 3MF row-vector 4x3 affine transform matrix:
// [m00 m01 m02; m10 m11 m12; m20 m21 m22; m30 m31 m32]
type affine3D [12]float64

func identityAffine3D() affine3D {
	return affine3D{
		1, 0, 0,
		0, 1, 0,
		0, 0, 1,
		0, 0, 0,
	}
}

func parseAffine3D(raw string) (affine3D, bool) {
	fields := strings.Fields(raw)
	if len(fields) != 12 {
		return identityAffine3D(), false
	}
	var m affine3D
	for i := 0; i < 12; i++ {
		v, err := strconv.ParseFloat(fields[i], 64)
		if err != nil {
			return identityAffine3D(), false
		}
		m[i] = v
	}
	return m, true
}

// multiplyAffine3D returns A * B in 3MF row-vector convention (apply A first, then B).
func multiplyAffine3D(a, b affine3D) affine3D {
	var out affine3D
	// Linear 3x3: rows 0..2
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			out[r*3+c] = a[r*3+0]*b[0*3+c] + a[r*3+1]*b[1*3+c] + a[r*3+2]*b[2*3+c]
		}
	}
	// Translation row 3: [a9 a10 a11] * B_linear + [b9 b10 b11]
	for c := 0; c < 3; c++ {
		out[9+c] = a[9]*b[0*3+c] + a[10]*b[1*3+c] + a[11]*b[2*3+c] + b[9+c]
	}
	return out
}

func (m affine3D) apply(x, y, z float64) (float64, float64, float64) {
	nx := m[0]*x + m[3]*y + m[6]*z + m[9]
	ny := m[1]*x + m[4]*y + m[7]*z + m[10]
	nz := m[2]*x + m[5]*y + m[8]*z + m[11]
	return nx, ny, nz
}

type componentRef struct {
	targetPath string // normalized lower-case zip path without leading "/"
	objectID   string
	transform  affine3D
}

type buildScene struct {
	components map[string][]componentRef // parent objectID -> referenced components
	items      []struct {
		objectID  string
		transform affine3D
	}
}

func normalizeModelZipPath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	p = strings.TrimPrefix(p, "/")
	p = path.Clean(p)
	p = strings.TrimPrefix(p, "/")
	return strings.ToLower(p)
}

// transformsForTarget returns all world affine transforms applied to a given (modelPath, objectID).
func (s *buildScene) transformsForTarget(modelZipPath, objectID string) []affine3D {
	if s == nil || len(s.items) == 0 {
		return nil
	}
	normPath := normalizeModelZipPath(modelZipPath)
	var out []affine3D
	for _, it := range s.items {
		// Direct item reference in the root 3dmodel.model
		if normPath == "3d/3dmodel.model" && it.objectID == objectID {
			out = append(out, it.transform)
		}
		// Component references from parent object
		if comps, ok := s.components[it.objectID]; ok {
			for _, comp := range comps {
				if comp.targetPath == normPath && (comp.objectID == "" || comp.objectID == objectID) {
					out = append(out, multiplyAffine3D(comp.transform, it.transform))
				}
			}
		}
	}
	return out
}

type parseMeta struct {
	filamentDensity float64
	fromGcode       bool
}

// Parse3MF reads a .3mf zip archive and extracts slicer metadata and 3D dimensions
func Parse3MF(reader io.ReaderAt, size int64, fileName string) (*Parsed3MF, error) {
	zr, err := zip.NewReader(reader, size)
	if err != nil {
		return nil, fmt.Errorf("erro ao abrir arquivo .3mf (não é um arquivo zip/3mf válido): %w", err)
	}

	result := &Parsed3MF{
		FileName: fileName,
	}
	meta := &parseMeta{}

	var (
		configFiles []*zip.File
		gcodeFiles  []*zip.File
		modelFiles  []*zip.File
		thumbFiles  []*zip.File
		rootModel   *zip.File
	)

	// 1. Classify entries so configs and root build transforms are read in deterministic order
	for _, f := range zr.File {
		nameLower := strings.ToLower(f.Name)

		if strings.HasSuffix(nameLower, ".config") ||
			(strings.Contains(nameLower, "metadata/") && strings.HasSuffix(nameLower, ".xml")) {
			configFiles = append(configFiles, f)
		} else if strings.HasSuffix(nameLower, ".json") &&
			!strings.Contains(nameLower, "plate_") &&
			!strings.Contains(nameLower, "filament_sequence") {
			configFiles = append(configFiles, f)
		}

		if strings.HasSuffix(nameLower, ".gcode") || strings.HasSuffix(nameLower, ".gcode.gz") {
			gcodeFiles = append(gcodeFiles, f)
		}

		if strings.HasSuffix(nameLower, ".model") {
			modelFiles = append(modelFiles, f)
			if normalizeModelZipPath(nameLower) == "3d/3dmodel.model" {
				rootModel = f
			}
		}

		if (strings.HasSuffix(nameLower, ".png") || strings.HasSuffix(nameLower, ".jpg") || strings.HasSuffix(nameLower, ".jpeg")) &&
			(strings.Contains(nameLower, "plate_") || strings.Contains(nameLower, "thumbnail") || strings.Contains(nameLower, "top_file")) {
			thumbFiles = append(thumbFiles, f)
		}
	}

	// 2. Parse slicer config metadata (.config / .xml / .json)
	for _, f := range configFiles {
		nameLower := strings.ToLower(f.Name)
		rc, err := f.Open()
		if err != nil {
			continue
		}
		if strings.Contains(nameLower, "prusaslicer") || strings.Contains(nameLower, "slic3r") {
			parsePrusaConfig(rc, result, meta)
		} else {
			parseBambuConfigFile(rc, result, meta)
		}
		rc.Close()
	}

	// 3. Parse embedded sliced gcode comments (.gcode / .gcode.gz)
	for _, f := range gcodeFiles {
		nameLower := strings.ToLower(f.Name)
		rc, err := f.Open()
		if err != nil {
			continue
		}
		var r io.Reader = rc
		var gzr *gzip.Reader
		if strings.HasSuffix(nameLower, ".gz") {
			if g, gzErr := gzip.NewReader(rc); gzErr == nil {
				gzr = g
				r = gzr
			}
		}
		beforeW, beforeT := result.ProductWeightGrams, result.PrintMinutes
		parseGcodeComments(r, result)
		if (beforeW == 0 && result.ProductWeightGrams > 0) || (beforeT == 0 && result.PrintMinutes > 0) {
			meta.fromGcode = true
		}
		if gzr != nil {
			gzr.Close()
		}
		rc.Close()
	}

	// 4. Parse root build scene transforms from 3D/3dmodel.model (component & item scale/rotation)
	var scene *buildScene
	if rootModel != nil {
		if rc, err := rootModel.Open(); err == nil {
			scene = parseBuildScene(rc)
			rc.Close()
		}
	}

	// 5. Parse 3D model geometry (streaming low-allocation parser) with build transforms applied
	bounds := &modelBounds{
		minX: math.MaxFloat64, maxX: -math.MaxFloat64,
		minY: math.MaxFloat64, maxY: -math.MaxFloat64,
		minZ: math.MaxFloat64, maxZ: -math.MaxFloat64,
	}
	for _, f := range modelFiles {
		rc, err := f.Open()
		if err != nil {
			continue
		}
		parseModelDimensions(rc, normalizeModelZipPath(f.Name), scene, bounds)
		rc.Close()
	}

	// 6. Pick best thumbnail (prefer plate_1.png or thumbnail.png)
	for _, f := range thumbFiles {
		nameLower := strings.ToLower(f.Name)
		if result.ThumbnailBase64 == "" || strings.HasSuffix(nameLower, "/plate_1.png") || strings.HasSuffix(nameLower, "thumbnail.png") {
			rc, err := f.Open()
			if err != nil {
				continue
			}
			data, readErr := io.ReadAll(rc)
			rc.Close()
			if readErr == nil && len(data) > 0 {
				mime := "image/png"
				if strings.HasSuffix(nameLower, ".jpg") || strings.HasSuffix(nameLower, ".jpeg") {
					mime = "image/jpeg"
				}
				result.ThumbnailBase64 = fmt.Sprintf("data:%s;base64,%s", mime, base64.StdEncoding.EncodeToString(data))
			}
		}
	}

	// Format dimensions string if geometry vertices were found
	if bounds.hasVertices {
		result.DimXMm = math.Round((bounds.maxX-bounds.minX)*10) / 10
		result.DimYMm = math.Round((bounds.maxY-bounds.minY)*10) / 10
		result.DimZMm = math.Round((bounds.maxZ-bounds.minZ)*10) / 10
		result.Dimensions = fmt.Sprintf("%.1f x %.1f x %.1f mm", result.DimXMm, result.DimYMm, result.DimZMm)
	}
	if bounds.volumeCm3 > 0 {
		result.MeshVolumeCm3 = math.Round(bounds.volumeCm3*100) / 100
	}
	if bounds.surfaceAreaCm2 > 0 {
		result.SurfaceAreaCm2 = math.Round(bounds.surfaceAreaCm2*100) / 100
	}

	// Fill high-level layer height and infill if extracted in detailed settings
	if result.LayerHeight == "" && result.Settings.Quality.LayerHeight != "" {
		result.LayerHeight = result.Settings.Quality.LayerHeight
	}
	if result.Settings.Strength.InfillDensity != "" && result.InfillPercent == 0 {
		cleaned := strings.TrimSpace(strings.TrimSuffix(result.Settings.Strength.InfillDensity, "%"))
		if val, err := strconv.ParseFloat(cleaned, 64); err == nil {
			result.InfillPercent = int(math.Round(val))
		}
	}

	// Default fallback material & layer height before estimation
	if result.Material == "" {
		result.Material = "PLA"
	}
	if result.LayerHeight == "" {
		result.LayerHeight = "0.20mm"
	}

	hadSlicerWeight := result.ProductWeightGrams > 0
	hadSlicerTime := result.PrintMinutes > 0

	// 7. Physics-based fallback estimation when .3mf is an unsliced project/raw mesh
	if !hadSlicerWeight || !hadSlicerTime {
		estimateWeightAndTime(result, bounds, meta, !hadSlicerWeight, !hadSlicerTime)
	}

	switch {
	case hadSlicerWeight && hadSlicerTime:
		result.IsEstimated = false
		if meta.fromGcode {
			result.EstimationSource = "sliced_gcode"
		} else {
			result.EstimationSource = "sliced_metadata"
		}
	case !hadSlicerWeight && !hadSlicerTime:
		result.IsEstimated = true
		result.EstimationSource = "geometry_estimate"
		result.EstimationNote = "Arquivo .3mf de projeto (sem fatia/G-code). Peso e tempo foram estimados pela geometria 3D e perfil de fatiamento; para valores exatos do Bambu Studio, use Arquivo → Exportar → Exportar arquivo fatiado da placa (.gcode.3mf) ou ajuste os campos manualmente."
	default:
		result.IsEstimated = true
		result.EstimationSource = "partial_estimate"
		result.EstimationNote = "Parte dos dados veio do fatiador e o restante foi estimado pela geometria 3D. Confira peso e tempo antes de salvar."
	}

	// Serialize settings to JSON string for database storage
	if b, err := json.Marshal(result.Settings); err == nil {
		result.RawSettingsJSON = string(b)
	}

	return result, nil
}

func parseLeadingFloat(raw string, fallback float64) float64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	var sb strings.Builder
	for _, r := range raw {
		if (r >= '0' && r <= '9') || r == '.' || r == ',' {
			if r == ',' {
				sb.WriteRune('.')
			} else {
				sb.WriteRune(r)
			}
		} else if sb.Len() > 0 {
			break
		}
	}
	if sb.Len() == 0 {
		return fallback
	}
	v, err := strconv.ParseFloat(sb.String(), 64)
	if err != nil || v <= 0 {
		return fallback
	}
	return v
}

func estimateWeightAndTime(result *Parsed3MF, bounds *modelBounds, meta *parseMeta, needWeight, needTime bool) {
	density := meta.filamentDensity
	if density <= 0.5 || density > 3.0 {
		density = 1.24 // PLA standard density (g/cm³)
		matUpper := strings.ToUpper(result.Material)
		switch {
		case strings.Contains(matUpper, "PETG"):
			density = 1.27
		case strings.Contains(matUpper, "ABS"), strings.Contains(matUpper, "ASA"):
			density = 1.05
		case strings.Contains(matUpper, "TPU"):
			density = 1.21
		case strings.Contains(matUpper, "PA"), strings.Contains(matUpper, "NYLON"):
			density = 1.14
		}
	}

	infillPercent := result.InfillPercent
	if infillPercent <= 0 {
		infillPercent = 15
	}
	if infillPercent > 100 {
		infillPercent = 100
	}
	infillRatio := float64(infillPercent) / 100.0

	wallLoops := parseLeadingFloat(result.Settings.Strength.WallLoops, 2.0)
	if wallLoops < 1 {
		wallLoops = 1
	} else if wallLoops > 10 {
		wallLoops = 10
	}
	lineWidthMm := parseLeadingFloat(result.Settings.Quality.LineWidth, 0.42)
	if lineWidthMm < 0.2 || lineWidthMm > 1.2 {
		lineWidthMm = 0.42
	}
	layerHeightMm := parseLeadingFloat(result.LayerHeight, 0.20)
	if layerHeightMm < 0.06 || layerHeightMm > 0.60 {
		layerHeightMm = 0.20
	}
	topLayers := parseLeadingFloat(result.Settings.Strength.TopShellLayers, 4.0)
	bottomLayers := parseLeadingFloat(result.Settings.Strength.BottomShellLayers, 4.0)

	wallThicknessMm := wallLoops * lineWidthMm
	tbThicknessMm := ((topLayers + bottomLayers) / 2.0) * layerHeightMm
	avgShellCm := (0.72*wallThicknessMm + 0.28*tbThicknessMm) / 10.0

	if needWeight {
		var estWeightG float64
		if bounds.volumeCm3 > 0.05 {
			var effectiveVolCm3 float64
			if bounds.surfaceAreaCm2 > 0.1 {
				// Shell volume based on actual mesh surface area × wall/top-bottom thickness (0.85 corner factor)
				shellVolCm3 := math.Min(bounds.volumeCm3, bounds.surfaceAreaCm2*avgShellCm*0.85)
				interiorVolCm3 := math.Max(0, bounds.volumeCm3-shellVolCm3)
				effectiveVolCm3 = shellVolCm3 + interiorVolCm3*infillRatio
			} else {
				shellRatio := 0.20
				effectiveVolCm3 = bounds.volumeCm3 * (shellRatio + (1.0-shellRatio)*infillRatio)
			}
			estWeightG = math.Max(3.0, math.Round(effectiveVolCm3*density*10)/10)
		} else if bounds.hasVertices && result.DimXMm > 0 && result.DimYMm > 0 && result.DimZMm > 0 {
			bboxVolCm3 := (result.DimXMm * result.DimYMm * result.DimZMm) / 1000.0
			shellRatio := 0.20
			effectiveVolCm3 := bboxVolCm3 * 0.20 * (shellRatio + (1.0-shellRatio)*infillRatio)
			estWeightG = math.Max(5.0, math.Round(effectiveVolCm3*density*10)/10)
		}
		if estWeightG > 0 {
			result.ProductWeightGrams = estWeightG
			if result.Settings.Support.Enabled && result.SupportWeightGrams == 0 {
				result.SupportWeightGrams = math.Round(estWeightG*0.12*10) / 10
			}
		}
	}

	if needTime {
		totalG := result.ProductWeightGrams + result.SupportWeightGrams
		if totalG > 0 {
			// Modern FDM average throughput at 0.20mm layer height ~18 g/h, scaled by layer height & outer wall speed.
			heightFactor := math.Pow(layerHeightMm/0.20, 0.75)
			if heightFactor < 0.45 {
				heightFactor = 0.45
			} else if heightFactor > 1.60 {
				heightFactor = 1.60
			}
			speedFactor := 1.0
			if outerSpeed := parseLeadingFloat(result.Settings.Speed.OuterWallSpeed, 0); outerSpeed > 0 {
				speedFactor = math.Pow(outerSpeed/100.0, 0.25)
				if speedFactor < 0.72 {
					speedFactor = 0.72
				} else if speedFactor > 1.25 {
					speedFactor = 1.25
				}
			}
			gramsPerHour := 18.0 * heightFactor * speedFactor
			estMin := math.Round((totalG / gramsPerHour) * 60.0)
			if estMin < 15 {
				estMin = 15
			}
			result.PrintMinutes = estMin
		}
	}
}

// cleanMaterialName normalizes extracted filament material strings
func cleanMaterialName(val string) string {
	val = strings.Trim(val, `"' `)
	if strings.Contains(val, ";") || strings.Contains(val, ",") {
		parts := strings.FieldsFunc(val, func(r rune) bool {
			return r == ';' || r == ','
		})
		unique := make([]string, 0)
		seen := make(map[string]bool)
		for _, p := range parts {
			trimmed := strings.Trim(p, `"' `)
			if trimmed != "" && !seen[strings.ToLower(trimmed)] && isValidFilamentMaterial(trimmed) {
				seen[strings.ToLower(trimmed)] = true
				unique = append(unique, trimmed)
			}
		}
		if len(unique) > 0 {
			return strings.Join(unique, ", ")
		}
	}
	return val
}

// isValidFilamentMaterial filters out structural part types like "normal_part"
func isValidFilamentMaterial(val string) bool {
	if val == "" {
		return false
	}
	lower := strings.ToLower(val)
	invalidWords := []string{
		"normal_part", "modifier", "negative_volume", "model", "part",
		"volume", "true", "false", "null", "none", "undefined", "auto", "default",
	}
	for _, inv := range invalidWords {
		if lower == inv || strings.HasPrefix(lower, inv) {
			return false
		}
	}
	return true
}

// parseBambuConfigFile parses Bambu / OrcaSlicer project settings & XML
func parseBambuConfigFile(r io.Reader, out *Parsed3MF, meta *parseMeta) {
	data, err := io.ReadAll(r)
	if err != nil {
		return
	}

	content := string(data)
	if out.SlicerDetected == "" {
		out.SlicerDetected = "Bambu Studio / OrcaSlicer"
	}

	// 1. Prediction / estimated time
	if out.PrintMinutes == 0 {
		reTag := regexp.MustCompile(`(?i)<(?:prediction|estimated_time|print_time|total_time)>\s*([^<]+)\s*</(?:prediction|estimated_time|print_time|total_time)>`)
		if matches := reTag.FindAllStringSubmatch(content, -1); len(matches) > 0 {
			var totalMin float64
			for _, m := range matches {
				totalMin += parseTimeToMinutes(m[1])
			}
			if totalMin > 0 {
				out.PrintMinutes = totalMin
			}
		}

		if out.PrintMinutes == 0 {
			reMeta := regexp.MustCompile(`(?i)<metadata\s+[^>]*key=["'](?:prediction|estimated_time|print_time|total_time)["']\s+value=["']([^"']+)["']`)
			if matches := reMeta.FindAllStringSubmatch(content, -1); len(matches) > 0 {
				var totalMin float64
				for _, m := range matches {
					totalMin += parseTimeToMinutes(m[1])
				}
				if totalMin > 0 {
					out.PrintMinutes = totalMin
				}
			}
		}

		if out.PrintMinutes == 0 {
			reKV := regexp.MustCompile(`(?i)["'](?:prediction|estimated_time|print_time|total_time)["']\s*[:=]\s*["']?([^"',\r\n\]\}]+)["']?`)
			if match := reKV.FindStringSubmatch(content); len(match) > 1 {
				if min := parseTimeToMinutes(match[1]); min > 0 {
					out.PrintMinutes = min
				}
			}
		}
	}

	// 2. Weight (in grams)
	if out.ProductWeightGrams == 0 {
		reWeightTag := regexp.MustCompile(`(?i)<(?:weight|total_weight|filament_weight)>\s*([0-9.]+)\s*</(?:weight|total_weight|filament_weight)>`)
		if matches := reWeightTag.FindAllStringSubmatch(content, -1); len(matches) > 0 {
			var sumW float64
			for _, m := range matches {
				if w, err := strconv.ParseFloat(m[1], 64); err == nil && w > 0 {
					sumW += w
				}
			}
			if sumW > 0 {
				out.ProductWeightGrams = math.Round(sumW*100) / 100
			}
		}

		if out.ProductWeightGrams == 0 {
			reMetaWeight := regexp.MustCompile(`(?i)<metadata\s+[^>]*key=["'](?:weight|filament_used_g|used_g|total_weight)["']\s+value=["']([0-9.]+)["']`)
			if matches := reMetaWeight.FindAllStringSubmatch(content, -1); len(matches) > 0 {
				var sumW float64
				for _, m := range matches {
					if w, err := strconv.ParseFloat(m[1], 64); err == nil && w > 0 {
						sumW += w
					}
				}
				if sumW > 0 {
					out.ProductWeightGrams = math.Round(sumW*100) / 100
				}
			}
		}

		if out.ProductWeightGrams == 0 {
			reUsedG := regexp.MustCompile(`(?i)used_g=["']([0-9.]+)["']`)
			if matches := reUsedG.FindAllStringSubmatch(content, -1); len(matches) > 0 {
				var sumW float64
				for _, m := range matches {
					if w, err := strconv.ParseFloat(m[1], 64); err == nil && w > 0 {
						sumW += w
					}
				}
				if sumW > 0 {
					out.ProductWeightGrams = math.Round(sumW*100) / 100
				}
			}
		}

		if out.ProductWeightGrams == 0 {
			reUsedM := regexp.MustCompile(`(?i)used_m=["']([0-9.]+)["']`)
			if matches := reUsedM.FindAllStringSubmatch(content, -1); len(matches) > 0 {
				var sumM float64
				for _, m := range matches {
					if l, err := strconv.ParseFloat(m[1], 64); err == nil && l > 0 {
						sumM += l
					}
				}
				if sumM > 0 {
					out.ProductWeightGrams = math.Round(sumM*2.98*100) / 100
				}
			}
		}

		if out.ProductWeightGrams == 0 {
			reKVWeight := regexp.MustCompile(`(?i)["'](?:weight|filament_used_g|used_g|total_weight|filament_weight)["']\s*[:=]\s*["']?([0-9.]+)["']?`)
			if match := reKVWeight.FindStringSubmatch(content); len(match) > 1 {
				if w, err := strconv.ParseFloat(match[1], 64); err == nil && w > 0 {
					out.ProductWeightGrams = math.Round(w*100) / 100
				}
			}
		}
	}

	// 3. Material (strictly filament type, ignoring normal_part and other object types)
	if out.Material == "" {
		reFilamentType := []*regexp.Regexp{
			regexp.MustCompile(`(?i)<filament\s+[^>]*type=["']([A-Za-z0-9_\-+ ]+)["']`),
			regexp.MustCompile(`(?i)<filament_type>([A-Za-z0-9_\-+ ]+)</filament_type>`),
			regexp.MustCompile(`(?i)<metadata\s+[^>]*key=["']filament_types?["']\s+value=["']([^"']+)["']`),
			regexp.MustCompile(`(?i)["']filament_types?["']\s*:\s*(?:\[\s*["']?([^"',\]]+)["']?|["']?([^"',\r\n\]]+)["']?)`),
			regexp.MustCompile(`(?i)filament_types?\s*=\s*([^\r\n]+)`),
		}

		for _, re := range reFilamentType {
			if match := re.FindStringSubmatch(content); len(match) > 1 {
				val := strings.TrimSpace(match[1])
				if val == "" && len(match) > 2 {
					val = strings.TrimSpace(match[2])
				}
				val = cleanMaterialName(val)
				if isValidFilamentMaterial(val) {
					out.Material = val
					break
				}
			}
		}
	}

	extractKeyValueSettings(content, out, meta)
}

// extractScalarString unwraps Bambu/Orca JSON arrays (e.g. ["0.4"] -> "0.4") and trims scalar values.
func extractScalarString(v interface{}) string {
	if v == nil {
		return ""
	}
	switch typed := v.(type) {
	case string:
		return strings.TrimSpace(typed)
	case []interface{}:
		for _, el := range typed {
			if s := extractScalarString(el); s != "" {
				return s
			}
		}
		return ""
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	default:
		str := strings.TrimSpace(fmt.Sprintf("%v", v))
		if str == "<nil>" || str == "[]" {
			return ""
		}
		return strings.Trim(str, "[]")
	}
}

// extractKeyValueSettings parses settings formatted either as JSON or as key = value lines
func extractKeyValueSettings(content string, out *Parsed3MF, meta *parseMeta) {
	var rawMap map[string]interface{}
	if err := json.Unmarshal([]byte(content), &rawMap); err == nil {
		applyMapSettings(rawMap, out, meta)
		return
	}

	reKV := regexp.MustCompile(`(?i)["']?([a-zA-Z0-9_]+)["']?\s*[:=]\s*["']?([^"',\r\n\]\}]+)["']?`)
	matches := reKV.FindAllStringSubmatch(content, -1)
	m := make(map[string]interface{})
	for _, match := range matches {
		if len(match) > 2 {
			m[strings.TrimSpace(match[1])] = strings.TrimSpace(match[2])
		}
	}
	applyMapSettings(m, out, meta)
}

func applyMapSettings(m map[string]interface{}, out *Parsed3MF, meta *parseMeta) {
	getStr := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := m[k]; ok && v != nil {
				if str := extractScalarString(v); str != "" {
					return str
				}
			}
		}
		return ""
	}

	if meta != nil && meta.filamentDensity == 0 {
		if v := getStr("filament_density"); v != "" {
			if d, err := strconv.ParseFloat(v, 64); err == nil && d > 0.5 && d < 3.0 {
				meta.filamentDensity = d
			}
		}
	}

	if out.Material == "" {
		if v := getStr("filament_type", "filament_types"); v != "" {
			cleaned := cleanMaterialName(v)
			if isValidFilamentMaterial(cleaned) {
				out.Material = cleaned
			}
		}
	}

	// Quality
	if v := getStr("layer_height", "layerHeight"); v != "" {
		out.Settings.Quality.LayerHeight = formatMm(v)
		if out.LayerHeight == "" {
			out.LayerHeight = out.Settings.Quality.LayerHeight
		}
	}
	if v := getStr("initial_layer_print_height", "initial_layer_height", "first_layer_height"); v != "" {
		out.Settings.Quality.InitialLayerHeight = formatMm(v)
	}
	if v := getStr("line_width", "default_line_width", "extrusion_width"); v != "" {
		out.Settings.Quality.LineWidth = formatMm(v)
	}
	if v := getStr("seam_position"); v != "" {
		out.Settings.Quality.SeamPosition = v
	}

	// Strength
	if v := getStr("wall_loops", "perimeters", "walls"); v != "" {
		out.Settings.Strength.WallLoops = v
	}
	if v := getStr("top_shell_layers", "top_solid_layers"); v != "" {
		out.Settings.Strength.TopShellLayers = v
	}
	if v := getStr("bottom_shell_layers", "bottom_solid_layers"); v != "" {
		out.Settings.Strength.BottomShellLayers = v
	}
	if v := getStr("sparse_infill_density", "fill_density", "infill_density"); v != "" {
		if !strings.HasSuffix(v, "%") {
			if num, err := strconv.ParseFloat(v, 64); err == nil && num <= 1.0 {
				v = fmt.Sprintf("%d%%", int(num*100))
			} else {
				v = v + "%"
			}
		}
		out.Settings.Strength.InfillDensity = v
	}
	if v := getStr("sparse_infill_pattern", "fill_pattern", "infill_pattern"); v != "" {
		out.Settings.Strength.InfillPattern = strings.Title(strings.ToLower(v))
	}

	// Speed
	if v := getStr("outer_wall_speed", "perimeter_speed"); v != "" {
		out.Settings.Speed.OuterWallSpeed = formatSpeed(v)
	}
	if v := getStr("inner_wall_speed"); v != "" {
		out.Settings.Speed.InnerWallSpeed = formatSpeed(v)
	}
	if v := getStr("sparse_infill_speed", "infill_speed"); v != "" {
		out.Settings.Speed.InfillSpeed = formatSpeed(v)
	}
	if v := getStr("travel_speed"); v != "" {
		out.Settings.Speed.TravelSpeed = formatSpeed(v)
	}
	if v := getStr("initial_layer_speed", "first_layer_speed"); v != "" {
		out.Settings.Speed.InitialLayerSpeed = formatSpeed(v)
	}

	// Support
	if v := getStr("enable_support", "support_material"); v != "" {
		out.Settings.Support.Enabled = (v == "1" || strings.ToLower(v) == "true" || strings.ToLower(v) == "on")
	}
	if v := getStr("support_type"); v != "" {
		out.Settings.Support.SupportType = strings.Title(strings.ToLower(v))
	}
	if v := getStr("support_style", "support_material_style"); v != "" {
		out.Settings.Support.SupportStyle = strings.Title(strings.ToLower(strings.ReplaceAll(v, "_", " ")))
	}
	if v := getStr("support_threshold_angle"); v != "" {
		out.Settings.Support.ThresholdAngle = v + "°"
	}

	// Others
	if v := getStr("brim_type"); v != "" {
		out.Settings.Others.BrimType = strings.Title(strings.ToLower(strings.ReplaceAll(v, "_", " ")))
	}
	if v := getStr("nozzle_temperature", "temperature"); v != "" {
		out.Settings.Others.NozzleTemperature = v + " °C"
	}
	if v := getStr("bed_temperature", "hot_plate_temp"); v != "" {
		out.Settings.Others.BedTemperature = v + " °C"
	}
	if v := getStr("printer_model", "printer_preset"); v != "" {
		out.Settings.Others.PrinterModel = v
	}
	if v := getStr("nozzle_diameter"); v != "" {
		out.Settings.Others.NozzleDiameter = formatMm(v)
	}
}

func formatMm(val string) string {
	val = strings.TrimSpace(val)
	if !strings.HasSuffix(val, "mm") {
		return val + "mm"
	}
	return val
}

func formatSpeed(val string) string {
	val = strings.TrimSpace(val)
	if !strings.HasSuffix(val, "mm/s") {
		return val + " mm/s"
	}
	return val
}

// parsePrusaConfig parses PrusaSlicer key-value config
func parsePrusaConfig(r io.Reader, out *Parsed3MF, meta *parseMeta) {
	scanner := bufio.NewScanner(r)
	if out.SlicerDetected == "" {
		out.SlicerDetected = "PrusaSlicer"
	}

	contentBuilder := strings.Builder{}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		contentBuilder.WriteString(line + "\n")

		lineLower := strings.ToLower(line)
		if strings.Contains(lineLower, "filament used") || strings.Contains(lineLower, "filament_used") {
			parts := strings.Split(line, "=")
			if len(parts) >= 2 {
				valStr := strings.TrimSpace(parts[1])
				valStr = strings.TrimSuffix(valStr, "g")
				valStr = strings.TrimSpace(valStr)
				if val, err := strconv.ParseFloat(valStr, 64); err == nil && val > 0 && out.ProductWeightGrams == 0 {
					out.ProductWeightGrams = math.Round(val*100) / 100
				}
			}
		}

		if strings.Contains(lineLower, "estimated") && strings.Contains(lineLower, "time") {
			parts := strings.Split(line, "=")
			if len(parts) >= 2 {
				min := parseTimeToMinutes(strings.TrimSpace(parts[1]))
				if min > 0 && out.PrintMinutes == 0 {
					out.PrintMinutes = min
				}
			}
		}
	}

	extractKeyValueSettings(contentBuilder.String(), out, meta)
}

// parseGcodeComments inspects embedded gcode comments for slicing stats
func parseGcodeComments(r io.Reader, out *Parsed3MF) {
	scanner := bufio.NewScanner(r)
	buf := make([]byte, 1024*1024)
	scanner.Buffer(buf, 1024*1024)
	lineCount := 0

	for scanner.Scan() {
		lineCount++
		if out.ProductWeightGrams > 0 && out.PrintMinutes > 0 {
			break
		}
		if lineCount > 2000 && (out.ProductWeightGrams > 0 || out.PrintMinutes > 0) {
			break
		}

		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, ";") {
			continue
		}

		lineLower := strings.ToLower(line)

		if out.PrintMinutes == 0 && (strings.Contains(lineLower, "time") || strings.Contains(lineLower, "duration")) {
			if strings.Contains(lineLower, "printing time") ||
				strings.Contains(lineLower, "estimated time") ||
				strings.Contains(lineLower, "model time") ||
				strings.Contains(lineLower, "total estimated time") {
				parts := strings.Split(line, ":")
				if len(parts) >= 2 {
					timePart := strings.TrimSpace(strings.Join(parts[1:], ":"))
					if min := parseTimeToMinutes(timePart); min > 0 {
						out.PrintMinutes = min
					}
				}
				if out.PrintMinutes == 0 {
					partsEq := strings.Split(line, "=")
					if len(partsEq) >= 2 {
						timePart := strings.TrimSpace(partsEq[1])
						if min := parseTimeToMinutes(timePart); min > 0 {
							out.PrintMinutes = min
						}
					}
				}
			}
		}

		if out.ProductWeightGrams == 0 && strings.Contains(lineLower, "filament") {
			reW := regexp.MustCompile(`(?i)(?:filament\s+used|used\s+filament|total\s+filament)[^=:]*[=:]\s*([0-9.]+)`)
			if m := reW.FindStringSubmatch(line); len(m) > 1 {
				if w, err := strconv.ParseFloat(m[1], 64); err == nil && w > 0 {
					out.ProductWeightGrams = math.Round(w*100) / 100
				}
			}
			if out.ProductWeightGrams == 0 {
				reGram := regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*g\b`)
				if m := reGram.FindStringSubmatch(line); len(m) > 1 {
					if w, err := strconv.ParseFloat(m[1], 64); err == nil && w > 0 {
						out.ProductWeightGrams = math.Round(w*100) / 100
					}
				}
			}
		}
	}
}

// parseTimeToMinutes parses strings like "5h 38m 12s", "5h 38m", "338m", "05:38:12", "20280s" or "20280"
func parseTimeToMinutes(raw string) float64 {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" {
		return 0
	}

	reClock := regexp.MustCompile(`^(\d{1,2}):(\d{2})(?::(\d{2}))?$`)
	if m := reClock.FindStringSubmatch(raw); len(m) > 1 {
		h, _ := strconv.ParseFloat(m[1], 64)
		min, _ := strconv.ParseFloat(m[2], 64)
		sec := 0.0
		if len(m) > 3 && m[3] != "" {
			sec, _ = strconv.ParseFloat(m[3], 64)
		}
		return h*60.0 + min + math.Round(sec/60.0)
	}

	reH := regexp.MustCompile(`([0-9.]+)\s*h(?:our|ours|r)?\b`)
	reM := regexp.MustCompile(`([0-9.]+)\s*m(?:in|ins|inute|inutes)?\b`)
	reS := regexp.MustCompile(`([0-9.]+)\s*s(?:ec|ecs|econd|econds)?\b`)

	var hours, mins, secs float64
	hasUnit := false

	if m := reH.FindStringSubmatch(raw); len(m) > 1 {
		hours, _ = strconv.ParseFloat(m[1], 64)
		hasUnit = true
	}
	if m := reM.FindStringSubmatch(raw); len(m) > 1 {
		mins, _ = strconv.ParseFloat(m[1], 64)
		hasUnit = true
	}
	if m := reS.FindStringSubmatch(raw); len(m) > 1 {
		secs, _ = strconv.ParseFloat(m[1], 64)
		hasUnit = true
	}

	if hasUnit {
		total := hours*60.0 + mins + math.Round(secs/60.0)
		if total > 0 {
			return total
		}
	}

	reNum := regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)$`)
	if m := reNum.FindStringSubmatch(raw); len(m) > 1 {
		num, _ := strconv.ParseFloat(m[1], 64)
		if num > 300 {
			return math.Round(num / 60.0)
		}
		if num > 0 {
			return math.Round(num)
		}
	}

	return 0
}

type modelPoint32 struct {
	X, Y, Z float32
}

type modelBounds struct {
	minX, maxX     float64
	minY, maxY     float64
	minZ, maxZ     float64
	hasVertices    bool
	volumeCm3      float64
	surfaceAreaCm2 float64
	triangleCount  int
}

func (b *modelBounds) expand(x, y, z float64) {
	b.hasVertices = true
	if x < b.minX {
		b.minX = x
	}
	if x > b.maxX {
		b.maxX = x
	}
	if y < b.minY {
		b.minY = y
	}
	if y > b.maxY {
		b.maxY = y
	}
	if z < b.minZ {
		b.minZ = z
	}
	if z > b.maxZ {
		b.maxZ = z
	}
}

// extractTagAttr extracts the attribute value for name="value" (case-insensitive) from a raw XML tag byte slice without heap allocations.
func extractTagAttr(tag []byte, attrName string) ([]byte, bool) {
	n := len(tag)
	nameLen := len(attrName)
	for i := 0; i+nameLen+2 < n; i++ {
		if i > 0 {
			prev := tag[i-1]
			if prev != ' ' && prev != '\t' && prev != '\n' && prev != '\r' && prev != ':' {
				continue
			}
		}
		// Match attrName case-insensitively
		matched := true
		for j := 0; j < nameLen; j++ {
			c := tag[i+j]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != attrName[j] {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		k := i + nameLen
		for k < n && (tag[k] == ' ' || tag[k] == '\t') {
			k++
		}
		if k >= n || tag[k] != '=' {
			continue
		}
		k++
		for k < n && (tag[k] == ' ' || tag[k] == '\t') {
			k++
		}
		if k >= n || (tag[k] != '"' && tag[k] != '\'') {
			continue
		}
		quote := tag[k]
		start := k + 1
		end := bytes.IndexByte(tag[start:], quote)
		if end < 0 {
			return nil, false
		}
		return tag[start : start+end], true
	}
	return nil, false
}

// parseBuildScene extracts <component> and <item> transforms from 3D/3dmodel.model.
func parseBuildScene(r io.Reader) *buildScene {
	scene := &buildScene{
		components: make(map[string][]componentRef),
	}
	br := bufio.NewReaderSize(r, 32*1024)
	var currentObjID string

	for {
		if _, err := br.ReadBytes('<'); err != nil {
			break
		}
		tag, err := br.ReadBytes('>')
		if err != nil && len(tag) == 0 {
			break
		}
		trimmed := bytes.TrimSpace(tag)
		if len(trimmed) == 0 || trimmed[0] == '?' || trimmed[0] == '!' {
			continue
		}
		if bytes.HasPrefix(trimmed, []byte("/object")) {
			currentObjID = ""
			continue
		}
		if hasTagName(trimmed, "object") {
			if idBytes, ok := extractTagAttr(trimmed, "id"); ok {
				currentObjID = string(idBytes)
			}
			continue
		}
		if hasTagName(trimmed, "component") && currentObjID != "" {
			ref := componentRef{
				targetPath: "3d/3dmodel.model",
				transform:  identityAffine3D(),
			}
			if pBytes, ok := extractTagAttr(trimmed, "path"); ok {
				ref.targetPath = normalizeModelZipPath(string(pBytes))
			}
			if oidBytes, ok := extractTagAttr(trimmed, "objectid"); ok {
				ref.objectID = string(oidBytes)
			}
			if tBytes, ok := extractTagAttr(trimmed, "transform"); ok {
				if m, valid := parseAffine3D(string(tBytes)); valid {
					ref.transform = m
				}
			}
			scene.components[currentObjID] = append(scene.components[currentObjID], ref)
			continue
		}
		if hasTagName(trimmed, "item") {
			oidBytes, ok := extractTagAttr(trimmed, "objectid")
			if !ok {
				continue
			}
			m := identityAffine3D()
			if tBytes, ok := extractTagAttr(trimmed, "transform"); ok {
				if parsedM, valid := parseAffine3D(string(tBytes)); valid {
					m = parsedM
				}
			}
			scene.items = append(scene.items, struct {
				objectID  string
				transform affine3D
			}{
				objectID:  string(oidBytes),
				transform: m,
			})
		}
	}
	return scene
}

func hasTagName(tag []byte, name string) bool {
	if len(tag) < len(name) {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := tag[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != name[i] {
			return false
		}
	}
	if len(tag) == len(name) {
		return true
	}
	next := tag[len(name)]
	return next == ' ' || next == '\t' || next == '\n' || next == '\r' || next == '/' || next == '>'
}

// parseModelDimensions streams 3MF XML (.model) with minimal heap allocations,
// computing exact transformed bounding box, signed mesh volume, and surface area per mesh.
func parseModelDimensions(r io.Reader, zipPath string, scene *buildScene, bounds *modelBounds) {
	br := bufio.NewReaderSize(r, 64*1024)
	unitScale := 1.0
	var currentObjID string
	var vertices []modelPoint32
	var transforms []affine3D
	var signedVolumes []float64
	var surfaceAreas []float64

	flushMesh := func() {
		if len(vertices) == 0 {
			return
		}
		for idx := range transforms {
			if idx < len(signedVolumes) {
				bounds.volumeCm3 += math.Abs(signedVolumes[idx]) / 1000.0
			}
			if idx < len(surfaceAreas) {
				bounds.surfaceAreaCm2 += surfaceAreas[idx] / 100.0
			}
		}
		vertices = vertices[:0]
		signedVolumes = signedVolumes[:0]
		surfaceAreas = surfaceAreas[:0]
	}

	initTransforms := func() {
		transforms = scene.transformsForTarget(zipPath, currentObjID)
		if len(transforms) == 0 {
			transforms = []affine3D{identityAffine3D()}
		}
		signedVolumes = make([]float64, len(transforms))
		surfaceAreas = make([]float64, len(transforms))
	}

	for {
		if _, err := br.ReadBytes('<'); err != nil {
			break
		}
		tag, err := br.ReadBytes('>')
		if err != nil && len(tag) == 0 {
			break
		}
		if len(tag) < 2 {
			continue
		}
		// Trim trailing '>'
		if tag[len(tag)-1] == '>' {
			tag = tag[:len(tag)-1]
		}
		tag = bytes.TrimSpace(tag)
		if len(tag) == 0 || tag[0] == '?' || tag[0] == '!' {
			continue
		}

		// Fast path: <vertex .../> and <triangle .../> account for 99.99% of tags in large .model files
		first := tag[0]
		if first == 'v' || first == 'V' {
			if hasTagName(tag, "vertex") {
				xb, okX := extractTagAttr(tag, "x")
				yb, okY := extractTagAttr(tag, "y")
				zb, okZ := extractTagAttr(tag, "z")
				if okX && okY && okZ {
					vx, errX := strconv.ParseFloat(string(xb), 64)
					vy, errY := strconv.ParseFloat(string(yb), 64)
					vz, errZ := strconv.ParseFloat(string(zb), 64)
					if errX == nil && errY == nil && errZ == nil {
						vx *= unitScale
						vy *= unitScale
						vz *= unitScale
						if len(transforms) == 0 {
							initTransforms()
						}
						vertices = append(vertices, modelPoint32{
							X: float32(vx),
							Y: float32(vy),
							Z: float32(vz),
						})
						for _, m := range transforms {
							tx, ty, tz := m.apply(vx, vy, vz)
							bounds.expand(tx, ty, tz)
						}
					}
				}
			}
			continue
		}

		if first == 't' || first == 'T' {
			if hasTagName(tag, "triangle") {
				v1b, ok1 := extractTagAttr(tag, "v1")
				v2b, ok2 := extractTagAttr(tag, "v2")
				v3b, ok3 := extractTagAttr(tag, "v3")
				if ok1 && ok2 && ok3 {
					v1, err1 := strconv.Atoi(string(v1b))
					v2, err2 := strconv.Atoi(string(v2b))
					v3, err3 := strconv.Atoi(string(v3b))
					numV := len(vertices)
					if err1 == nil && err2 == nil && err3 == nil &&
						v1 >= 0 && v1 < numV && v2 >= 0 && v2 < numV && v3 >= 0 && v3 < numV {
						p1 := vertices[v1]
						p2 := vertices[v2]
						p3 := vertices[v3]
						x1, y1, z1 := float64(p1.X), float64(p1.Y), float64(p1.Z)
						x2, y2, z2 := float64(p2.X), float64(p2.Y), float64(p2.Z)
						x3, y3, z3 := float64(p3.X), float64(p3.Y), float64(p3.Z)

						for idx, m := range transforms {
							ax, ay, az := m.apply(x1, y1, z1)
							bx, by, bz := m.apply(x2, y2, z2)
							cx, cy, cz := m.apply(x3, y3, z3)

							// Signed tetrahedron volume (mm³)
							vSigned := (-cx*by*az + bx*cy*az + cx*ay*bz - ax*cy*bz - bx*ay*cz + ax*by*cz) / 6.0
							signedVolumes[idx] += vSigned

							// Triangle surface area (mm²) = 0.5 * |(b-a) x (c-a)|
							ux, uy, uz := bx-ax, by-ay, bz-az
							wx, wy, wz := cx-ax, cy-ay, cz-az
							nx := uy*wz - uz*wy
							ny := uz*wx - ux*wz
							nz := ux*wy - uy*wx
							surfaceAreas[idx] += 0.5 * math.Sqrt(nx*nx+ny*ny+nz*nz)
						}
						bounds.triangleCount++
					}
				}
			}
			continue
		}

		if first == '/' {
			if hasTagName(tag[1:], "mesh") {
				flushMesh()
			} else if hasTagName(tag[1:], "object") {
				flushMesh()
				currentObjID = ""
				transforms = nil
			}
			continue
		}

		if (first == 'm' || first == 'M') && hasTagName(tag, "model") {
			if ub, ok := extractTagAttr(tag, "unit"); ok {
				switch strings.ToLower(string(ub)) {
				case "micron":
					unitScale = 0.001
				case "millimeter":
					unitScale = 1.0
				case "centimeter":
					unitScale = 10.0
				case "inch":
					unitScale = 25.4
				}
			}
			continue
		}

		if (first == 'm' || first == 'M') && hasTagName(tag, "mesh") {
			flushMesh()
			initTransforms()
			continue
		}

		if (first == 'o' || first == 'O') && hasTagName(tag, "object") {
			flushMesh()
			if idBytes, ok := extractTagAttr(tag, "id"); ok {
				currentObjID = string(idBytes)
			} else {
				currentObjID = ""
			}
			transforms = nil
			continue
		}
	}

	flushMesh()
}
