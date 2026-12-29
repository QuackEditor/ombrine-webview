package engine

import (
	"image/color"
	"testing"
)

func TestRangeShadowAcrossBands(t *testing.T) {
	tp, _ := loadTouchSelPage(t, `<style>
 body{background:white}
 input{position:absolute;top:270px;left:0;appearance:none;margin:0;border:0;padding:0;width:220px;height:6px}
 input::-webkit-slider-runnable-track{height:6px;background:blue}
 input::-webkit-slider-thumb{appearance:none;width:40px;height:40px;margin-top:-17px;background:red;box-shadow:0 0 0 10px lime}
 .big input::-webkit-slider-thumb{width:80px}
 </style><div id=wrap><input type=range id=r value=0></div>`)
	lime, white := color.RGBA{0, 255, 0, 255}, color.RGBA{255, 255, 255, 255}
	tp.waitPixel("initial shadow", 20, 250, lime)
	tp.Eval("r.value = 100")
	tp.waitPixel("moved shadow", 200, 250, lime)
	tp.waitPixel("cleared old shadow", 20, 250, white)
	tp.Eval("wrap.className = 'big'")
	tp.waitPixel("wider thumb", 150, 273, color.RGBA{255, 0, 0, 255})
}
