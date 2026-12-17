package messaging

import (
	"html"
	"strings"
)

// tarjetaHorario is the schedule card of «Tu fecha y horario» and «Cambio en tu horario»: a dark ticket with the
// AEP level, «Sesión 2 · Grupo 3», the day, the weight classes of the session and weigh-in / start / lot, under the
// body of the base email. Empty when the athlete has no date (the variables come from athletes).
func tarjetaHorario(vars map[string]string) string {
	if vars["dia"] == "" || vars["hora"] == "" {
		return ""
	}
	e := func(k string) string { return html.EscapeString(strings.TrimSpace(vars[k])) }
	const font = "font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif"
	etiqueta := ""
	if n := e("nivel"); n != "" {
		etiqueta = `<span style="display:inline-block;padding:4px 10px;border-radius:999px;background:#c42b3e;color:#ffffff;font-size:12px;font-weight:700;letter-spacing:1px">` + n + `</span>&nbsp;&nbsp;`
	}
	grupo := ""
	if g := e("grupo"); g != "" {
		grupo = `<span style="color:#f3b6bf;font-size:13px;font-weight:700;letter-spacing:1.5px;text-transform:uppercase">` + g + `</span>`
	}
	sesion := ""
	if s := e("sesion"); s != "" {
		sesion = `<tr><td style="padding:2px 24px 18px;color:#cfc4c6;font-size:15px;line-height:22px">` + s + `</td></tr>`
	}
	dato := func(icono, titulo, valor string) string {
		return `<td valign="top" style="padding:0 6px;text-align:center"><div style="line-height:24px">` + icono + `</div>` +
			`<div style="margin-top:6px;color:#9a8f91;font-size:11px;font-weight:700;letter-spacing:1.2px;text-transform:uppercase">` + titulo + `</div>` +
			`<div style="margin-top:4px;color:#ffffff;font-size:17px;font-weight:800;white-space:nowrap">` + valor + `</div></td>`
	}
	lote := ""
	if l := e("lote"); l != "" {
		lote = dato(icono("shirt", "Lote"), "Lote", l)
	}
	return `<table role="presentation" width="100%" cellpadding="0" cellspacing="0"><tr><td style="padding:4px 32px 20px">` +
		`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#141011;border-radius:16px;overflow:hidden;` + font + `">` +
		`<tr><td style="height:6px;line-height:6px;font-size:0;background:#c42b3e">&nbsp;</td></tr>` +
		`<tr><td style="padding:18px 24px 0">` + etiqueta + grupo + `</td></tr>` +
		`<tr><td style="padding:12px 24px 2px;color:#ffffff;font-size:30px;line-height:36px;font-weight:800;text-transform:capitalize">` + icono("calendar-days", "Día") + `&nbsp;` + e("dia") + `</td></tr>` +
		sesion +
		`<tr><td style="padding:0 16px"><div style="border-top:2px dashed #3d3436;height:0;line-height:0;font-size:0">&nbsp;</div></td></tr>` +
		`<tr><td style="padding:18px 18px 22px"><table role="presentation" width="100%" cellpadding="0" cellspacing="0"><tr>` +
		dato(icono("scale", "Pesaje"), "Pesaje", e("pesaje")) + dato(icono("flag", "Inicio"), "Inicio", e("hora")) + lote +
		`</tr></table></td></tr></table></td></tr></table>`
}

// iconosEmail: Lucide icons as PNG (Gmail and Outlook do not render SVG), served by the public web.
const iconosEmail = "https://grscup.com/img/email/lucide-"

func icono(nombre, alt string) string {
	return `<img src="` + iconosEmail + nombre + `.png" width="24" height="24" alt="` + alt + `" style="display:inline-block;width:24px;height:24px;border:0;vertical-align:middle">`
}
