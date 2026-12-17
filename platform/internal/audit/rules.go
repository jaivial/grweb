package audit

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jaivial/grweb/platform/pkg/events"
)

// notifRule turns an event into a team notification (Figma page 49 · "Shell · notificaciones").
// nivel is one of info · ok · aviso · error (anything else is stored as info).
type notifRule func(e events.Event, d map[string]any) (titulo, cuerpo, enlace, nivel, permiso string, ok bool)

var estados = map[string]string{"borrador": "Borrador", "proximamente": "Próximamente", "inscripciones": "Inscripciones abiertas", "completas": "Completas", "hoy": "Hoy", "finalizado": "Finalizado", "archivada": "Archivada"}

var notifRules = map[string]notifRule{
	"evento.estado": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		return "La competición pasa a «" + estados[str(d["estado"])] + "»", "Antes: " + estados[str(d["anterior"])], "/evento", "info", "", true
	},
	"competition.estado_programado": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		return "Cambio de estado programado", "Pasará a «" + estados[str(d["estado"])] + "»", "/evento", "info", "evento.editar", true
	},
	"competition.integracion_probada": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		if str(d["estado"]) != "error" {
			return "", "", "", "", "", false
		}
		return "La integración «" + str(d["tipo"]) + "» falla", str(d["error"]), "/sistema/integraciones", "error", "integraciones.config", true
	},
	"identity.miembro_anadido": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		return str(d["nombre"]) + " se ha unido al equipo", "", "/equipo", "ok", "equipo.gestionar", true
	},
	"cms.voluntario_solicitado": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		cuerpo := "Revisa la disponibilidad y asígnale un puesto."
		if d["esMenor"] == true {
			cuerpo = "Es menor de edad: necesitarás la autorización de su tutor."
		}
		return "Nueva solicitud de voluntariado", cuerpo, "/voluntarios", "info", "web.editar", true
	},
	"cms.club_solicitado": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		return "Nueva solicitud de club", "«" + str(d["nombre"]) + "» espera revisión antes de aparecer en /clubs.", "/clubs", "info", "web.editar", true
	},
	"athletes.importacion_confirmada": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		return "Acta de la AEP importada", fmt.Sprintf("%v nuevos · %v con cambios · %v bajas · %v filas con errores omitidas", d["nuevos"], d["cambios"], d["bajas"], d["errores"]), "/atletas", "ok", "atletas.editar", true
	},
	"athletes.solicitud_creada": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		nivel := "info"
		cuerpo := "Revísala a mano y publícala en la lista de atletas."
		if str(d["tipo"]) == "cambio_perfil" {
			return "Cambio de perfil · " + str(d["nombre"]), "Revisa los cambios: nada se aplica hasta que los apruebes.", "/atletas/solicitudes", nivel, "atletas.editar", true
		}
		if str(d["tipo"]) == "autorizacion" {
			return "Autorización de tutor · " + str(d["nombre"]), "Revisa la autorización firmada: al aprobarla su ficha pasa a ser pública.", "/atletas/solicitudes/" + str(d["id"]), "aviso", "atletas.editar", true
		}
		if d["esMenor"] == true {
			nivel = "aviso"
			cuerpo = "Es menor de edad: necesitarás la autorización de su tutor antes de publicarla."
		}
		return "Nueva solicitud de atleta · " + str(d["nombre"]), cuerpo, "/atletas/solicitudes", nivel, "atletas.editar", true
	},
	"athletes.cupon_agotado": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		return "Cupón agotado", "«" + str(d["codigo"]) + "» ha llegado a su límite de usos.", "/atletas/inscripcion", "aviso", "atletas.editar", true
	},
	"athletes.alta_volumen_alto": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		return fmt.Sprintf("%v altas de atleta en 24 h", d["total"]), "Es mucho más de lo normal: revisa si son spam. El formulario sigue abierto.", "/atletas/solicitudes", "aviso", "atletas.editar", true
	},
	"checkin.duplicado": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		return "Entrada usada en dos puertas", "«" + str(d["codigo"]) + "» entró por dos puestos en menos de 2 minutos: revísalo en Taquilla.", "/checkin", "aviso", "checkin.escanear", true
	},
	"smtp.estado": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		if d["ok"] == true {
			return "El email vuelve a funcionar", "Los mensajes en cola salen ya.", "/emails/salida", "ok", "campanas.enviar", true
		}
		return "El servidor de email no responde", str(d["servidor"]) + ": " + str(d["error"]) + ". Los mensajes esperan en la cola.", "/emails/salida", "error", "campanas.enviar", true
	},
	"horarios.publicados": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		return fmt.Sprintf("Horarios v%v publicados", d["version"]), fmt.Sprintf("%v cambios · %v avisos por email", d["cambios"], d["avisos"]), "/horarios", "ok", "horarios.publicar", true
	},
	"resultados.publicacion": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		return "Resultados publicados", strings.Join(strs(d["categorias"]), " · "), "/resultados", "ok", "resultados.publicar", true
	},
	"campana.enviada": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		return "Campaña enviada: «" + str(d["nombre"]) + "»", resumenCanales(d), "/campanas", "ok", "campanas.enviar", true
	},
	"campana.error": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		return "Una campaña programada no salió", str(d["error"]), "/campanas", "error", "campanas.enviar", true
	},
	"sorteo.confirmado": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		return "Ganador del sorteo: boleto " + str(d["numero"]), "Publicado en /sorteo", "/sorteo", "ok", "sorteo.gestionar", true
	},
	"sorteo.realizado": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		return "Ganador del sorteo: " + str(d["participanteNombre"]), fmt.Sprintf("Elegido entre %v participantes", d["total"]), "/sorteo?tab=sortear", "ok", "sorteo.sortear", true
	},
	"identity.invitacion_creada": func(e events.Event, d map[string]any) (string, string, string, string, string, bool) {
		return "Invitación enviada", str(d["email"]), "/equipo", "info", "equipo.gestionar", true
	},
}

// kpiRules map an event to counter deltas of the dashboard. Only events that happen exactly once per fact may
// feed a counter (entrada.creada, compra confirmada…): they arrive with the services of roadmap steps 07–13.
var kpiRules = map[string]func(d map[string]any) map[string]int64{}

// resumen is the human sentence of the activity feed ("Sara añadió a Pablo al equipo").
func resumen(e events.Event) string {
	var d map[string]any
	_ = json.Unmarshal(e.Data, &d)
	switch e.Type {
	case "competition.creada":
		return "creó la competición «" + str(d["nombre"]) + "»"
	case "competition.actualizada":
		return "editó los datos del evento"
	case "competition.inscripcion_actualizada":
		return "actualizó la inscripción de la AEP"
	case "competition.como_llegar_actualizado":
		return "actualizó «Cómo llegar»"
	case "competition.modulos_actualizados":
		if d["activo"] == true {
			return "activó el módulo «" + str(d["modulo"]) + "»"
		}
		return "desactivó el módulo «" + str(d["modulo"]) + "»"
	case "competition.checklist_actualizado":
		if d["hecho"] == true {
			return "completó «" + str(d["paso"]) + "» en la puesta en marcha"
		}
		return "reabrió «" + str(d["paso"]) + "» en la puesta en marcha"
	case "competition.integracion_actualizada":
		return "configuró la integración «" + str(d["tipo"]) + "»"
	case "competition.integracion_probada":
		return "probó la integración «" + str(d["tipo"]) + "»: " + str(d["estado"])
	case "competition.estado_programado":
		return "programó el estado «" + estados[str(d["estado"])] + "»"
	case "competition.archivada":
		return "archivó la competición"
	case "evento.estado":
		return "cambió el estado a «" + estados[str(d["estado"])] + "»"
	case "identity.miembro_anadido":
		if str(d["via"]) == "invitacion" {
			return "aceptó la invitación al equipo"
		}
		return "añadió a " + str(d["nombre"]) + " al equipo"
	case "identity.miembro_actualizado":
		return "cambió el rol o el estado de un miembro"
	case "identity.miembro_eliminado":
		return "quitó a un miembro del equipo"
	case "identity.rol_actualizado":
		if d["soloExige2fa"] == true {
			if d["exige2fa"] == true {
				return "exigió verificación en dos pasos al rol «" + str(d["slug"]) + "»"
			}
			return "dejó de exigir verificación en dos pasos al rol «" + str(d["slug"]) + "»"
		}
		return "editó los permisos del rol «" + str(d["slug"]) + "»"
	case "identity.invitacion_creada":
		return "invitó a una persona al equipo"
	case "identity.sesion_revocada":
		return "cerró una sesión de un miembro"
	case "identity.rol_creado":
		return "creó el rol «" + str(d["nombre"]) + "»"
	case "identity.rol_eliminado":
		return "borró el rol «" + str(d["slug"]) + "»"
	case "identity.invitacion_revocada":
		return "revocó una invitación"
	case "identity.dos_factores_cambiado":
		if d["activado"] == true {
			return "activó la verificación en dos pasos"
		}
		return "desactivó la verificación en dos pasos"
	case "web.publicada":
		switch d["pagina"] {
		case "publico":
			return "publicó cambios de /publico"
		case "en":
			return "publicó cambios de la versión en inglés"
		}
		return "publicó cambios de la web"
	case "legal.publicado":
		return "publicó la versión " + str(d["version"]) + " de «" + str(d["tipo"]) + "»"
	case "cms.legal_borrador":
		return "guardó un borrador de «" + str(d["tipo"]) + "»"
	case "cms.seccion_actualizada":
		return "editó una sección de la home"
	case "cms.secciones_reordenadas":
		return "reordenó las secciones de la home"
	case "cms.voluntario_solicitado":
		return "envió una solicitud de voluntariado"
	case "entrada.creada":
		return fmt.Sprintf("hizo una reserva manual de %v persona(s)", d["personas"])
	case "entrada.anulada":
		return "anuló la entrada " + str(d["codigo"])
	case "entrada.cambiada":
		return fmt.Sprintf("cambió una entrada de %v a %v personas", d["antes"], d["personas"])
	case "entradas.bulk":
		return fmt.Sprintf("aplicó «%s» a %v reservas", str(d["accion"]), d["afectadas"])
	case "entradas.sesion_guardada":
		return "guardó la sesión «" + str(d["nombre"]) + "»"
	case "entradas.exportadas":
		return fmt.Sprintf("exportó %v reservas a CSV", d["filas"])
	case "espera.oferta":
		return fmt.Sprintf("ofreció %v plaza(s) a la lista de espera", d["personas"])
	case "checkin.duplicado":
		return "la entrada " + str(d["codigo"]) + " se usó en dos puertas"
	case "messaging.plantilla_guardada":
		return "editó la plantilla de email «" + str(d["nombre"]) + "»"
	case "messaging.automatizacion":
		if d["activa"] == true {
			return "activó la automatización «" + str(d["nombre"]) + "»"
		}
		return "desactivó la automatización «" + str(d["nombre"]) + "»"
	case "smtp.estado":
		if d["ok"] == true {
			return "el servidor de email vuelve a funcionar"
		}
		return "el servidor de email ha dejado de responder"
	case "crm.contacto_rectificado":
		return "rectificó los datos de un contacto"
	case "crm.rgpd_acceso":
		return "exportó los datos de un contacto (derecho de acceso)"
	case "crm.rgpd_supresion":
		return "suprimió un contacto (derecho de supresión)"
	case "crm.exportado":
		return fmt.Sprintf("exportó %v contactos a CSV", d["filas"])
	case "crm.segmento_guardado":
		return "guardó el segmento «" + str(d["nombre"]) + "»"
	case "crm.baja_manual":
		return "añadió una baja a mano"
	case "crm.aviso_evento_creado":
		return "añadió un contacto avisado de GRS Cup 3"
	case "crm.aviso_evento_editado":
		return "corrigió un contacto avisado de GRS Cup 3"
	case "crm.aviso_evento_borrado":
		return "quitó un contacto avisado de GRS Cup 3"
	case "horarios.borrador":
		if a := str(d["accion"]); a != "" {
			return a
		}
		return "editó el borrador de los horarios"
	case "horarios.grupos":
		return fmt.Sprintf("%s: %v atletas asignados a su grupo, %v sin grupo", str(d["accion"]), d["movidos"], d["quitados"])
	case "horarios.generados":
		if d["flights"] != nil { // records before the dates replaced the flights (15-nov)
			return fmt.Sprintf("generó %v flights para %v atletas", d["flights"], d["atletas"])
		}
		return fmt.Sprintf("generó %v sesiones para %v atletas", d["sesiones"], d["atletas"])
	case "horarios.publicados":
		return fmt.Sprintf("publicó la versión v%v de los horarios", d["version"])
	case "horarios.retirados":
		return "retiró los horarios publicados"
	case "horarios.visibilidad":
		if d["visible"] == true {
			return "activó «Publicar horarios» (los horarios se ven en la web)"
		}
		return "desactivó «Publicar horarios» (la web muestra «Próximamente»)"
	case "horarios.sesion":
		cuando := "la sesión de las " + str(d["hora"]) + " (" + str(d["dia"]) + ")"
		switch str(d["estado"]) {
		case "en_curso":
			return "puso en marcha " + cuando
		case "finalizado":
			return "dio por terminada " + cuando
		}
		if r, _ := d["retrasoMin"].(float64); r > 0 {
			return fmt.Sprintf("marcó %v min de retraso en %s", r, cuando)
		}
		return "devolvió " + cuando + " a programada"
	case "horarios.flight": // records before 15-nov
		switch str(d["estado"]) {
		case "en_curso":
			return "puso el flight " + str(d["codigo"]) + " en la plataforma"
		case "finalizado":
			return "dio por terminado el flight " + str(d["codigo"])
		}
		if r, _ := d["retrasoMin"].(float64); r > 0 {
			return fmt.Sprintf("marcó %v min de retraso en el flight %s", r, str(d["codigo"]))
		}
		return "devolvió el flight " + str(d["codigo"]) + " a programado"
	case "directo.cambio":
		a, _ := d["antes"].(map[string]any)
		b, _ := d["despues"].(map[string]any)
		switch {
		case str(b["fase"]) == "finalizado" && str(a["fase"]) != "finalizado":
			return "dio por terminada la competición en directo"
		case str(b["fase"]) == "en_directo" && str(a["fase"]) != "en_directo":
			if b["flight"] != nil {
				return "empezó el directo con el flight " + str(b["flight"])
			}
			return "empezó el directo con la sesión de las " + str(b["hora"])
		case b["pausa"] == true && a["pausa"] != true:
			return "activó la pausa técnica"
		case b["pausa"] != true && a["pausa"] == true:
			return "reanudó el directo tras la pausa"
		case fmt.Sprint(a["retrasoMin"]) != fmt.Sprint(b["retrasoMin"]):
			return fmt.Sprintf("cambió el retraso del directo a %v min", b["retrasoMin"])
		}
		if b["flight"] != nil {
			return "pasó la mesa al flight " + str(b["flight"])
		}
		return "pasó la mesa a la sesión de las " + str(b["hora"])
	case "directo.correccion_registrada":
		a, _ := d["antes"].(map[string]any)
		b, _ := d["despues"].(map[string]any)
		res := map[string]string{"valido": "válido", "nulo": "nulo", "renuncia": "renuncia"}
		return fmt.Sprintf("corrigió el %v.º intento de %s: %s → %s (%s)", d["numero"], strings.ToLower(str(d["movimiento"])), res[str(a["resultado"])], res[str(b["resultado"])], str(d["motivo"]))
	case "directo.retransmision":
		a, _ := d["antes"].(map[string]any)
		b, _ := d["despues"].(map[string]any)
		switch {
		case a["visible"] == true && b["visible"] != true:
			return "ocultó el vídeo de /en-directo"
		case a["visible"] != true && b["visible"] == true:
			return "volvió a mostrar el vídeo de /en-directo"
		case str(a["streamUrl"]) != str(b["streamUrl"]) && str(b["streamUrl"]) == "":
			return "quitó la emisión de /en-directo (antes: " + str(a["streamUrl"]) + ")"
		case str(a["streamUrl"]) != str(b["streamUrl"]) && str(a["streamUrl"]) == "":
			return "puso la emisión de /en-directo: " + str(b["streamUrl"])
		case str(a["streamUrl"]) != str(b["streamUrl"]):
			return "cambió la emisión de /en-directo: " + str(b["streamUrl"]) + " (antes: " + str(a["streamUrl"]) + ")"
		}
		return "cambió la repetición de /en-directo: " + firstNonEmpty(str(b["replayUrl"]), "la misma emisión")
	case "directo.pantalla_rotada":
		return "generó un nuevo enlace para la pantalla del pabellón"
	case "resultados.publicacion":
		return "publicó los resultados de " + strings.Join(strs(d["categorias"]), ", ")
	case "resultados.retirada":
		return "retiró de /resultados la categoría " + str(d["categoria"])
	case "campana.creada":
		return "creó la campaña «" + str(d["nombre"]) + "»"
	case "campana.borrada":
		return "borró la campaña «" + str(d["nombre"]) + "»"
	case "campana.programada":
		return "programó la campaña «" + str(d["nombre"]) + "»"
	case "campana.desprogramada":
		return "quitó la programación de «" + str(d["nombre"]) + "»"
	case "campana.iniciada":
		return fmt.Sprintf("empezó a enviar «%s» a %v destinos", str(d["nombre"]), d["destinatarios"])
	case "campana.pausada":
		return "pausó el envío de «" + str(d["nombre"]) + "»"
	case "campana.reanudada":
		return "reanudó el envío de «" + str(d["nombre"]) + "»"
	case "campana.cancelada":
		return "canceló la campaña «" + str(d["nombre"]) + "»"
	case "campana.enviada":
		return "terminó de enviarse «" + str(d["nombre"]) + "» (" + resumenCanales(d) + ")"
	case "campana.error":
		return "una campaña programada no pudo salir: " + str(d["error"])
	case "ia.diseno":
		return "pidió a la IA en «" + str(d["campana"]) + "»: «" + str(d["instruccion"]) + "»"
	case "sorteo.configuracion":
		return "cambió la configuración del sorteo"
	case "sorteo.venta_abierta":
		return "abrió la venta de boletos del sorteo"
	case "sorteo.venta_cerrada":
		if m := str(d["motivo"]); m != "" {
			return "se cerró la venta del sorteo (" + m + ")"
		}
		return "cerró la venta de boletos del sorteo"
	case "sorteo.checklist":
		return "marcó «" + str(d["punto"]) + "» como " + map[string]string{"hecho": "hecho", "no_aplica": "no aplica", "pendiente": "pendiente"}[str(d["estado"])]
	case "sorteo.reembolso":
		return fmt.Sprintf("reembolsó una compra de %v boletos (%s)", d["boletos"], str(d["motivo"]))
	case "sorteo.exportado":
		return fmt.Sprintf("exportó %v compras del sorteo a CSV", d["filas"])
	case "sorteo.congelado":
		return fmt.Sprintf("congeló la lista del sorteo (%v boletos)", d["total"])
	case "sorteo.ejecutado":
		return "sorteó: salió el boleto " + str(d["numero"])
	case "sorteo.confirmado":
		return "confirmó el boleto ganador " + str(d["numero"])
	case "sorteo.repetido":
		return "repitió el sorteo (" + str(d["motivo"]) + ")"
	case "sorteo.participantes_actualizados":
		switch str(d["accion"]) {
		case "alta":
			return "añadió un participante al sorteo"
		case "baja":
			return "borró un participante del sorteo"
		case "inyeccion":
			return fmt.Sprintf("inyectó %v números de boleto en el sorteo (%v ya existían)", d["insertados"], d["omitidos"])
		}
		return "actualizó los participantes del sorteo"
	case "sorteo.sorteos_actualizados":
		return "creó el sorteo «" + str(d["nombre"]) + "»"
	case "sorteo.realizado":
		return "realizó el sorteo: ganó «" + str(d["participanteNombre"]) + "»"
	case "athletes.plaza_ofrecida":
		return "ofreció una plaza libre a un atleta de la reserva (enlace de pago)"
	case "athletes.inscripcion_pagada":
		return "se inscribió y pagó la cuota"
	case "athletes.inscripcion_reserva":
		return "se apuntó a la lista de reserva"
	case "athletes.devolucion_referido":
		return "recibió una devolución por invitar a otro atleta"
	case "athletes.reembolso":
		return "reembolsó un pago de inscripción"
	case "athletes.cupon_guardado":
		return "guardó el cupón «" + str(d["codigo"]) + "»"
	case "athletes.cupon_borrado":
		return "borró un cupón"
	case "athletes.cupon_agotado":
		return "agotó el cupón «" + str(d["codigo"]) + "»"
	case "athletes.referido_ajustado":
		return "cambió los ajustes de un código de referido"
	case "athletes.inscripcion_configurada":
		return "cambió la configuración de la inscripción"
	case "athletes.formulario_creado":
		return "creó el formulario «" + str(d["nombre"]) + "»"
	case "athletes.formulario_guardado":
		return "guardó el formulario «" + str(d["nombre"]) + "»"
	case "athletes.formulario_borrado":
		return "borró el formulario «" + str(d["nombre"]) + "»"
	case "athletes.formulario_duplicado":
		return "duplicó un formulario"
	case "athletes.formulario_estado":
		return "cambió el estado de un formulario a " + str(d["estado"])
	case "athletes.formulario_enviado":
		return "envió un formulario a sus atletas"
	case "athletes.atleta_creado":
		return "añadió a " + str(d["nombre"]) + " a los atletas"
	case "athletes.atleta_actualizado":
		return "editó los datos de competición de un atleta"
	case "athletes.perfil_actualizado":
		if d["origen"] == "area" {
			return "editó su perfil desde el área del atleta"
		}
		return "editó el perfil público de un atleta"
	case "athletes.foto_subida":
		return "subió su foto desde el área del atleta"
	case "athletes.previa_pesaje":
		return "guardó sus alturas de rack y primeros intentos"
	case "athletes.promocionado":
		return "pasó a un atleta de reserva a confirmado"
	case "athletes.pesaje_registrado":
		return "registró un pesaje"
	case "athletes.pesaje_decidido":
		if d["accion"] == "cambiar_categoria" {
			return "cambió de categoría a un atleta tras el pesaje"
		}
		return "marcó que un atleta no compite tras el pesaje"
	case "athletes.enlace_area_enviado":
		return "envió a un atleta el enlace a su área"
	case "athletes.perfil_existe_enviado":
		return fmt.Sprintf("envió «Tu perfil de atleta ya existe» con contraseña inicial a %v atletas", d["emails"])
	case "fans.creado":
		return "creó la cuenta de directo «" + str(d["alias"]) + "»"
	case "fans.editado":
		return "editó la cuenta de directo «" + str(d["alias"]) + "» (" + strings.Join(strs(d["campos"]), ", ") + ")"
	case "fans.borrado":
		return "borró la cuenta de directo «" + str(d["alias"]) + "»"
	case "juegos.activo":
		if b, _ := d["activo"].(bool); b {
			return "activó los juegos (GRS Porra y GRS Fantasy) en la web"
		}
		return "desactivó los juegos (GRS Porra y GRS Fantasy) en la web"
	case "fans.reset_enviado":
		return "envió a «" + str(d["alias"]) + "» un enlace para cambiar la contraseña"
	case "fans.baneado":
		return "baneó la cuenta de directo «" + str(d["alias"]) + "»"
	case "athletes.autorizacion_pedida":
		return "pidió la autorización del tutor de " + str(d["nombre"])
	case "athletes.atleta_borrado":
		return "borró a un atleta y sus datos"
	case "athletes.solicitud_creada":
		if str(d["tipo"]) == "cambio_perfil" {
			return "envió un cambio de perfil de su ficha"
		}
		if str(d["tipo"]) == "autorizacion" {
			return "subió la autorización firmada de su tutor"
		}
		return "envió una solicitud de alta de atleta"
	case "athletes.solicitud_actualizada":
		return resumenSolicitudActualizada(d)
	case "athletes.solicitud_aprobada":
		if str(d["tipo"]) == "cambio_perfil" {
			return "aprobó un cambio de perfil de " + str(d["nombre"])
		}
		if str(d["tipo"]) == "autorizacion" {
			return "aprobó la autorización del tutor de " + str(d["nombre"])
		}
		return "aprobó el alta de atleta de " + str(d["nombre"])
	case "athletes.solicitud_rechazada":
		if str(d["tipo"]) == "cambio_perfil" {
			s := "rechazó un cambio de perfil de " + str(d["nombre"])
			if m := str(d["motivo"]); m != "" {
				s += " (" + m + ")"
			}
			return s
		}
		if str(d["tipo"]) == "autorizacion" {
			return "rechazó la autorización del tutor de " + str(d["nombre"]) + " (" + str(d["motivo"]) + ")"
		}
		return "rechazó el alta de atleta de " + str(d["nombre"])
	case "athletes.importacion_confirmada":
		return "importó el acta de la AEP «" + str(d["archivo"]) + "»"
	case "athletes.seguimiento_confirmado":
		return "confirmó un aviso de «Avísame cuando compita»"
	case "cms.club_solicitado":
		return "propuso el club «" + str(d["nombre"]) + "» para el directorio"
	case "cms.club_en_revision":
		return "abrió la solicitud del club «" + str(d["nombre"]) + "»"
	case "cms.voluntario_aceptado":
		return "aceptó a un voluntario en " + str(d["puesto"]) + " (" + str(d["turno"]) + ")"
	case "cms.voluntario_autorizacion":
		return "subió la autorización del tutor de un voluntario menor"
	case "cms.voluntario_rechazado":
		return "rechazó una solicitud de voluntariado"
	case "cms.voluntario_estado":
		if d["quitado"] == true {
			return "sacó a un voluntario del equipo (vuelve a «en revisión»)"
		}
		if str(d["estado"]) == "revision" {
			return "marcó una solicitud de voluntariado como en revisión"
		}
		return "devolvió una solicitud de voluntariado a nuevas"
	case "cms.voluntario_puesto":
		return fmt.Sprintf("cambió a %v las personas que necesita «%s»", d["objetivo"], str(d["rol"]))
	case "cms.voluntario_briefing":
		if r := str(d["rol"]); r != "" {
			return "escribió a los voluntarios de «" + r + "»: " + str(d["asunto"])
		}
		return "envió un briefing al equipo de voluntarios: " + str(d["asunto"])
	case "cms.club_aprobado":
		return "aprobó el club «" + str(d["nombre"]) + "» y lo publicó en /clubs"
	case "cms.club_rechazado":
		return "rechazó la solicitud del club «" + str(d["nombre"]) + "»"
	case "cms.medio_subido":
		return "subió una imagen"
	case "cms.medio_actualizado":
		return "editó una imagen"
	case "cms.medio_eliminado":
		return "borró una imagen"
	}
	if col, accion, ok := cmsCollection(e.Type); ok {
		return accion + " " + col
	}
	return e.Type
}

// resumenSolicitudActualizada says what happened to the request: «cambió el estado» left out which one (and a
// cancel or a delete read the same).
func resumenSolicitudActualizada(d map[string]any) string {
	cambio := str(d["tipo"]) == "cambio_perfil"
	switch str(d["accion"]) {
	case "cancelada":
		if cambio {
			return "canceló su cambio de perfil"
		}
		return "canceló una solicitud de atleta"
	case "borrada":
		return "borró una solicitud de atleta rechazada"
	case "enlazada":
		return "enlazó una solicitud de atleta con su ficha"
	case "ampliada":
		return "añadió cambios a su cambio de perfil pendiente"
	}
	switch str(d["estado"]) {
	case "revision":
		if cambio {
			return "marcó un cambio de perfil como en revisión"
		}
		return "marcó una solicitud de atleta como en revisión"
	case "pendiente":
		if cambio {
			return "devolvió un cambio de perfil a la cola"
		}
		return "devolvió una solicitud de atleta a la cola"
	}
	return "cambió el estado de una solicitud de atleta"
}

// cmsCollection turns "cms.<coleccion>_<accion>" into a Spanish verb and object.
func cmsCollection(t string) (string, string, bool) {
	rest, ok := strings.CutPrefix(t, "cms.")
	if !ok {
		return "", "", false
	}
	i := strings.LastIndex(rest, "_")
	if i < 0 {
		return "", "", false
	}
	col := map[string]string{"faq": "una pregunta frecuente", "patrocinadores": "un patrocinador", "seo": "el SEO de una ruta", "redirecciones": "una redirección",
		"paginas": "una página", "blog": "una entrada del blog", "albumes": "un álbum", "voluntarios": "una solicitud de voluntariado", "clubs": "un club"}[rest[:i]]
	accion := map[string]string{"creado": "creó", "actualizado": "editó", "eliminado": "borró", "reordenado": "reordenó"}[rest[i+1:]]
	if col == "" || accion == "" {
		return "", "", false
	}
	if accion == "reordenó" {
		col = "la lista (" + rest[:i] + ")"
	}
	return col, accion, true
}

func str(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func strs(v any) []string {
	l, _ := v.([]any)
	out := make([]string, 0, len(l))
	for _, x := range l {
		out = append(out, str(x))
	}
	return out
}

// resumenCanales: «1.388 emails · 612 WhatsApp · 3 fallidos» from the progress of a campaign event.
func resumenCanales(d map[string]any) string {
	var out []string
	fall := 0.0
	for _, c := range []struct{ k, l string }{{"email", "emails"}, {"whatsapp", "WhatsApp"}} {
		if m, ok := d[c.k].(map[string]any); ok {
			n, _ := m["enviados"].(float64)
			f, _ := m["fallidos"].(float64)
			fall += f
			out = append(out, fmt.Sprintf("%v %s", n, c.l))
		}
	}
	if fall > 0 {
		out = append(out, fmt.Sprintf("%v fallidos", fall))
	}
	return strings.Join(out, " · ")
}

// firstNonEmpty returns the first non-empty string.
func firstNonEmpty(v ...string) string {
	for _, x := range v {
		if x != "" {
			return x
		}
	}
	return ""
}
