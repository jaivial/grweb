import { isPlatformBrowser } from '@angular/common';
import { Injectable, PLATFORM_ID, computed, inject, signal } from '@angular/core';
import { GrToasts } from '@grcup/ui';
import { Competitions } from '../../core/competitions';
import { EntradasApi, type Bootstrap, type Compacta, type EscaneoIn, type Resultado } from '../entradas/api';

/** A queued offline scan: codes only (no names), kept until it can be sent even across logouts. */
export interface Cola extends EscaneoIn {
  clave: string;
}

/**
 * What the scanner and the page of the scanned booking share: station and session, the list downloaded for scanning
 * without network, and the offline queue (kept on the device, sent when the network is back).
 */
@Injectable({ providedIn: 'root' })
export class Checkin {
  private readonly api = inject(EntradasApi);
  private readonly toasts = inject(GrToasts);
  private readonly comps = inject(Competitions);
  private readonly browser = isPlatformBrowser(inject(PLATFORM_ID));
  readonly boot = signal<Bootstrap | null>(null);
  readonly puesto = signal('');
  readonly sesion = signal('');
  readonly online = signal(true);
  readonly cola = signal<Cola[]>([]);
  /** The same QR in front of the camera is read once every 3 s (kept here, so it also holds when coming back from a booking page). */
  ultimo = { v: '', at: 0 };
  readonly cid = computed(() => this.comps.current()?.id ?? '');
  readonly sesionNombre = computed(() => this.boot()?.sesiones.find((s) => s.id === this.sesion())?.nombre ?? '');
  readonly dentroSesion = computed(() => (this.boot()?.lista ?? []).filter((x) => x.s === this.sesion()).reduce((a, x) => a + x.d, 0));
  readonly reservasSesion = computed(() => (this.boot()?.lista ?? []).filter((x) => x.s === this.sesion()).reduce((a, x) => a + x.p, 0));

  constructor() {
    if (this.browser) this.online.set(navigator.onLine);
  }

  private clave(k: string): string {
    return `gr-checkin-${k}-${this.cid()}`;
  }

  /** Loads stations, sessions and the compact list; true when a station saved on this device has to be resumed. */
  async cargar(silencioso = false): Promise<boolean> {
    if (!this.browser) return false;
    this.cola.set(JSON.parse(localStorage.getItem(this.clave('cola')) ?? '[]') as Cola[]);
    const prefs = JSON.parse(localStorage.getItem(this.clave('puesto')) ?? '{}') as { puesto?: string; sesion?: string };
    try {
      const b = await this.api.bootstrap(this.cid());
      localStorage.setItem(this.clave('lista'), JSON.stringify(b));
      this.boot.set(b);
    } catch {
      // Offline reload: the last list downloaded on this device, if it is recent (it holds names).
      const raw = localStorage.getItem(this.clave('lista'));
      const b = raw ? (JSON.parse(raw) as Bootstrap) : null;
      if (b && Date.now() - new Date(b.generado).getTime() < 48 * 3600_000) this.boot.set(b);
      else localStorage.removeItem(this.clave('lista'));
      this.online.set(false);
    }
    if (silencioso) return false;
    if (!this.puesto() && !prefs.puesto) this.puesto.set(this.boot()?.puestos.find((p) => p.tipo !== 'pesaje')?.nombre ?? '');
    if (!this.sesion()) this.sesion.set(prefs.sesion ?? this.boot()?.actual ?? this.boot()?.sesiones[0]?.id ?? '');
    if (prefs.puesto && !this.puesto()) {
      this.puesto.set(prefs.puesto);
      return true;
    }
    return false;
  }

  /** Keeps the station and session of this device. */
  empezar(): void {
    if (!this.browser) return;
    localStorage.setItem(this.clave('puesto'), JSON.stringify({ puesto: this.puesto(), sesion: this.sesion() }));
  }

  /** Checks a QR or a code: on the server, or against the downloaded list without network. */
  async comprobar(b: { qr?: string; codigo?: string }): Promise<Resultado> {
    try {
      if (!this.online()) throw new Error('offline');
      return await this.api.escanear(this.cid(), { ...b, puesto: this.puesto(), sesionId: this.sesion() });
    } catch (e) {
      if (e instanceof Error && e.message !== 'offline' && navigator.onLine) throw e;
      this.online.set(false);
      return this.local(b);
    }
  }

  /** Registers the entry (queued on the device when there is no network). `qr` is the QR read, so it is not a manual entry. */
  async confirmar(x: Resultado, personas: number, qr: string, forzar = false): Promise<Resultado> {
    const clave = crypto.randomUUID();
    const b: EscaneoIn = { ...(qr ? { qr } : { codigo: x.codigo }), puesto: this.puesto(), sesionId: this.sesion(), confirmar: true, personas, forzar, clave, escaneadoAt: new Date().toISOString() };
    try {
      if (!this.online()) throw new Error('offline');
      const r = await this.api.escanear(this.cid(), b);
      this.actualizarLocal(x.codigo, r.dentro);
      return r;
    } catch {
      // No network: queue it (kept on this device until it can be sent).
      const c = [...this.cola(), { ...b, clave }];
      this.cola.set(c);
      localStorage.setItem(this.clave('cola'), JSON.stringify(c));      this.actualizarLocal(x.codigo, x.dentro + personas);
      return { ...x, registrado: true, mensaje: `Guardado sin conexión · se validará al volver la red · ${c.length} en cola` };
    }
  }

  /** Offline answer from the downloaded list (the server re-checks the signature when the queue is sent). */
  private local(b: { qr?: string; codigo?: string }): Resultado {
    const cod = b.codigo ?? (b.qr?.startsWith('E:') ? b.qr.split(':')[1] : '');
    const lista = this.boot()?.lista ?? [];
    // A ticket may cover several days: the row of the day this station is entering.
    const dias = lista.filter((e: Compacta) => e.c === cod);
    const x = dias.find((e: Compacta) => e.s === this.sesion()) ?? dias[0];
    const base = {
      codigo: cod, nombre: x?.n ?? '', personas: x?.p ?? 0, dentro: x?.d ?? 0, pendientes: x ? x.p - x.d : 0, entradaId: x?.i,
      // The downloaded list only holds the days still to come: its position is not the day number of the ticket.
      sesion: this.boot()?.sesiones.find((s) => s.id === x?.s)?.nombre ?? '', registrado: false,
    } as Resultado;
    if (!x) return { ...base, resultado: 'invalida', mensaje: 'No está en la lista descargada.' };
    if (x.s !== this.sesion()) {
      // The list holds the days still to come: say which ones this ticket has, as the server does.
      const nombres = dias.map((e) => this.boot()?.sesiones.find((s) => s.id === e.s)?.nombre ?? '').filter(Boolean);
      return { ...base, resultado: 'otra_sesion', mensaje: nombres.length ? 'Su entrada es para «' + nombres.join(', ') + '».' : 'Su entrada es para otra sesión.' };
    }
    if (x.d >= x.p) return { ...base, resultado: 'ya_usada', mensaje: 'Ya ha entrado todo el grupo (según este dispositivo).' };
    return { ...base, resultado: 'valida', mensaje: `${x.p - x.d} persona${x.p - x.d === 1 ? '' : 's'} · sin conexión` };
  }

  private actualizarLocal(cod: string, dentro: number): void {
    const b = this.boot();
    if (!b) return;
    // Only the row of the day this station is entering (a ticket may cover several days).
    this.boot.set({ ...b, lista: b.lista.map((e) => (e.c === cod && e.s === this.sesion() ? { ...e, d: dentro } : e)) });
  }

  /** Sends the queue: idempotent keys, the server resolves duplicates. */
  async sincronizar(): Promise<void> {
    const c = this.cola();
    if (!c.length || !navigator.onLine) return;
    try {
      const r = await this.api.lote(this.cid(), c);
      this.cola.set([]);
      localStorage.setItem(this.clave('cola'), '[]');
      this.online.set(true);
      const problemas = r.resultados.filter((x) => !x.registrado).length;
      this.toasts.success(`${c.length} escaneos enviados`, problemas ? `${problemas} con incidencias: revísalos en Taquilla.` : 'Todo validado.');
      void this.cargar(true);
    } catch {
      /* still offline */
    }
  }

  /** Heartbeat of the station (queue waiting to be sent). */
  async ping(): Promise<void> {
    if (!this.puesto()) return;
    await this.api.ping(this.cid(), this.puesto(), this.cola().length).catch(() => undefined);
  }
}
