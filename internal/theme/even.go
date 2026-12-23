package theme

import (
	"image/color"
	"math"

	"charm.land/lipgloss/v2"
)

// evenSteps is finer than rampSteps: the chart's neighbouring half rows must differ evenly.
const evenSteps = 256

// CPUArea colours the CPU chart by height h in [0,1]: the CPU gradient's colours, spaced so
// no row jumps more than another. Needs 256 colours or more.
func (t Theme) CPUArea(h float64) color.Color {
	if len(t.areaLUT) == 0 {
		return t.CPU(h)
	}
	return t.areaLUT[int(math.Round(max(0, min(1, h))*evenSteps))]
}

// evenRamp blends the stops in OKLab, spaced so every step looks equally big.
func evenRamp(stops ...string) []color.Color {
	pts := make([][3]float64, len(stops))
	at := make([]float64, len(stops)) // distance along the ramp to each stop
	for i, s := range stops {
		pts[i] = toOKLab(lipgloss.Color(s))
		if i > 0 {
			a, b := pts[i-1], pts[i]
			at[i] = at[i-1] + math.Hypot(math.Hypot(b[0]-a[0], b[1]-a[1]), b[2]-a[2])
		}
	}
	out := make([]color.Color, evenSteps+1)
	seg := 1
	for i := range out {
		d := at[len(at)-1] * float64(i) / evenSteps
		for seg < len(at)-1 && d > at[seg] {
			seg++
		}
		a, b, f := pts[seg-1], pts[seg], (d-at[seg-1])/(at[seg]-at[seg-1])
		out[i] = fromOKLab([3]float64{a[0] + (b[0]-a[0])*f, a[1] + (b[1]-a[1])*f, a[2] + (b[2]-a[2])*f})
	}
	return out
}

// toOKLab and fromOKLab convert sRGB to a space where distance matches what the eye sees.
func toOKLab(c color.Color) [3]float64 {
	lin := func(v uint32) float64 {
		x := float64(v>>8) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	cr, cg, cb, _ := c.RGBA()
	r, g, b := lin(cr), lin(cg), lin(cb)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return [3]float64{
		0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*s,
	}
}

func fromOKLab(p [3]float64) color.Color {
	l := math.Pow(p[0]+0.3963377774*p[1]+0.2158037573*p[2], 3)
	m := math.Pow(p[0]-0.1055613458*p[1]-0.0638541728*p[2], 3)
	s := math.Pow(p[0]-0.0894841775*p[1]-1.2914855480*p[2], 3)
	enc := func(x float64) uint8 {
		x = max(0, min(1, x))
		if x <= 0.0031308 {
			x *= 12.92
		} else {
			x = 1.055*math.Pow(x, 1/2.4) - 0.055
		}
		return uint8(math.Round(255 * x))
	}
	return color.RGBA{
		enc(4.0767416621*l - 3.3077115913*m + 0.2309699292*s),
		enc(-1.2684380046*l + 2.6097574011*m - 0.3413193965*s),
		enc(-0.0041960863*l - 0.7034186147*m + 1.7076147010*s), 0xff,
	}
}
