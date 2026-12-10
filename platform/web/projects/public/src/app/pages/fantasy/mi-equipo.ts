import { RouterLink } from '@angular/router';
/**
 * fantasy/mi-equipo.ts — /fantasy y /fantasy/salas/:id/equipo (Figma «72 · /fantasy» · Mi equipo): mi alineación en
 * mi sala del día (exactamente 5 atletas, sin suplentes), la nota media, el valor del equipo y el saldo.
 */
import { isPlatformBrowser } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, PLATFORM_ID, PendingTasks, computed, effect, inject, signal, untracked } from '@angular/core';
import { GrButton, GrIcon, GrSkeleton } from '@grcup/ui';
import { Cms } from '../../core/cms';
import { FanSession, codigoError } from '../../core/fan';
import { FantasyStore, Juegos, JuegosEnVivo, JuegosEstado, recargaAgrupada, type AtletaDetalle, type AtletaMercado, mensajeError, nota2 } from '../../core/juegos';
import { monedas } from '../porra/formato';
import { I18n } from '../../core/i18n';
import { Seo } from '../../core/seo';
import { Page } from '../../layout/page';
import { applySeo } from '../content';
import { HojaJugador, PistaFutsal, type AtletaPista } from './pista';
import { JuegosNav } from '../porra/componentes';
import { AvisoConexion, BarraSala, FantasyCabecera, GrAviso, SinSala, colorNota } from './componentes';

const T = {
  es: {
    titulo: 'GRS Fantasy · Mi equipo',
    miga: 'Mi equipo',
    desc: 'Tu alineación de fútbol sala: exactamente 5 atletas, sin suplentes. Cada atleta tiene una nota de 0,0 a 10,0 y tu nota es la media de los 5.',
    errorOp: 'No hemos podido completar la operación',
    monta: 'Monta tu equipo',
    montaTxt: 'Entra con tu cuenta del directo, únete a una sala y ficha a tus 5 atletas con 1.000.000 de monedas fantasy.',
    entrar: 'Entrar para jugar',
    tuJornadaAria: 'Tu equipo del evento',
    notaMedia: 'Nota media',
    saldo: 'Saldo',
    verMenos: 'Ver menos',
    verMas: 'Ver puesto y valor del equipo',
    tuPuesto: 'Tu puesto',
    valorEquipo: 'Valor del equipo',
    alineacion: 'Alineación',
    toca: 'Toca un jugador para ver su ficha',
    tuJornada: 'Tu equipo del evento',
    quedan: (n: number, m: string) => `Te quedan ${n} ${n === 1 ? 'plaza' : 'plazas'} y ${m} monedas`,
    fichaLibres: 'Ficha libres a su valor o paga un clausulazo al dueño.',
    completa: (m: string) => `Alineación completa · te quedan ${m} monedas`,
    vende: 'Vende a un atleta para liberar plaza o paga un clausulazo para cambiarlo.',
    irMercado: 'Ir al mercado',
    tocaVender: 'Toca un jugador para ver su ficha o venderlo. Las posiciones son solo visuales.',
    conNota: (n: number, p: number) => `${n}/${p} con nota`,
    puesto: (n: number) => n + '.º',
    deJugadores: (n: number) => `de ${n} ${n === 1 ? 'jugador' : 'jugadores'}`,
    saldoFantasy: 'Saldo fantasy',
    nAtletas: (n: number, incompleta: boolean) => `${n} ${n === 1 ? 'atleta' : 'atletas'} · ${incompleta ? 'alineación incompleta' : 'alineación completa'}`,
    jugando: 'jugando',
    seoTitulo: 'GRS Fantasy · GR Strength Cup',
    seoDesc: 'Ficha atletas con monedas virtuales en la GR Strength Cup: salas entre amigos, 5 atletas por alineación, cláusulas en vivo y una nota de 0 a 10 por rendimiento.',
  },
  en: {
    titulo: 'GRS Fantasy · My team',
    miga: 'My team',
    desc: "Your futsal line-up: exactly 5 athletes, no substitutes. Each athlete has a score from 0.0 to 10.0 and your score is the average of the 5.",
    errorOp: "We couldn't complete the operation",
    monta: 'Build your team',
    montaTxt: 'Sign in with your live stream account, join a league and sign your 5 athletes with 1,000,000 fantasy coins.',
    entrar: 'Sign in to play',
    tuJornadaAria: 'Your event team',
    notaMedia: 'Average score',
    saldo: 'Balance',
    verMenos: 'See less',
    verMas: 'See place and team value',
    tuPuesto: 'Your place',
    valorEquipo: 'Team value',
    alineacion: 'Line-up',
    toca: 'Tap a player to see their profile',
    tuJornada: 'Your event team',
    quedan: (n: number, m: string) => `You have ${n} ${n === 1 ? 'place' : 'places'} and ${m} coins left`,
    fichaLibres: 'Sign free athletes at their value or pay a buy-out to the owner.',
    completa: (m: string) => `Line-up complete · you have ${m} coins left`,
    vende: 'Sell an athlete to free a place or pay a buy-out to swap them.',
    irMercado: 'Go to the market',
    tocaVender: 'Tap a player to see their profile or sell them. Positions are only visual.',
    conNota: (n: number, p: number) => `${n}/${p} with a score`,
    puesto: (n: number) => {
      const r = n % 100;
      return n + (r >= 11 && r <= 13 ? 'th' : n % 10 === 1 ? 'st' : n % 10 === 2 ? 'nd' : n % 10 === 3 ? 'rd' : 'th');
    },
    deJugadores: (n: number) => `of ${n} ${n === 1 ? 'player' : 'players'}`,
    saldoFantasy: 'Fantasy balance',
    nAtletas: (n: number, incompleta: boolean) => `${n} ${n === 1 ? 'athlete' : 'athletes'} · ${incompleta ? 'line-up incomplete' : 'line-up complete'}`,
    jugando: 'playing',
    seoTitulo: 'GRS Fantasy · GR Strength Cup',
    seoDesc: 'Sign athletes with virtual coins at the GR Strength Cup: leagues among friends, 5 athletes per line-up, live release clauses and a 0 to 10 performance score.',
  },
};

@Component({
  selector: 'gr-mi-equipo-page',
  imports: [RouterLink, Page, GrButton, GrIcon, GrSkeleton, AvisoConexion, BarraSala, FantasyCabecera, GrAviso, HojaJugador, JuegosNav, PistaFutsal, SinSala],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <gr-page [title]="t().titulo" [juego]="true" [compacto]="!!sala()">
      <!-- Figma 171:72205: en móvil con sala, cabecera solo para SEO y el aviso legal va en el botón (i) de la barra -->
      <div [class]="sala() ? 'max-lg:sr-only lg:contents' : 'contents'">
        <gr-fantasy-cabecera [titulo]="t().titulo" [migas]="[t().miga]" [descripcion]="t().desc" />
      </div>
      <div [class]="sala() ? 'hidden lg:contents' : 'contents'">
        <gr-juegos-nav juego="fantasy" activa="equipo" [pestanas]="!store.cargando() && !(store.cargandoEquipo() && !equipo()) && !sala()" />
      </div>

      @if (sala(); as s) {
        <gr-barra-sala [salaId]="s.id" [nombre]="s.nombre" [estado]="s.estado" [miembros]="s.miembros ?? store.clas()?.filas.length ?? 0" [plazas]="s.plazas ?? 0" activa="equipo" />
      }
      @if (vivo.caida()) { <gr-aviso-conexion /> }
      @if (error()) {
        <gr-aviso tono="error" [titulo]="t().errorOp">{{ error() }}</gr-aviso>
      }

      @if (store.cargando()) {
        <div class="grid gap-6 lg:grid-cols-[minmax(0,680px)_minmax(0,1fr)]" aria-busy="true">
          <!-- UX6-R1-9: en móvil, la altura de la tarjeta de estado que suele sustituirlo -->
          <gr-skeleton class="h-[285px] rounded-2xl lg:h-auto lg:aspect-[680/760]" />
          <gr-skeleton class="hidden h-64 rounded-lg lg:block" />
        </div>
      } @else if (!fan.conSesion()) {
        <div class="flex flex-col items-center gap-3 rounded-2xl border border-dashed border-line-strong bg-bg-card/40 px-6 py-14 text-center">
          <span class="flex size-14 items-center justify-center rounded-full border border-info/50 bg-info/12 text-info"><gr-icon name="users" [size]="24" /></span>
          <p class="text-display-xs">{{ t().monta }}</p>
          <p class="max-w-md text-body-s text-text-tertiary">{{ t().montaTxt }}</p>
          <button grButton variant="primary" icon="user-plus" (click)="entrar()">{{ t().entrar }}</button>
        </div>
      } @else if (store.cargandoEquipo() && !equipo()) {
        <gr-skeleton class="block aspect-[358/500] rounded-2xl lg:aspect-[680/760] lg:max-w-[680px]" />
      } @else if (!sala()) {
        <gr-sin-sala />
      } @else {
        <div class="grid gap-5 lg:grid-cols-[minmax(0,680px)_minmax(0,1fr)] lg:items-start lg:gap-8">
          <!-- Móvil (Figma 171:72205): los 4 KPIs en una tira -->
          <dl class="grid grid-cols-4 divide-x divide-line-subtle rounded-lg border border-line-subtle bg-bg-card py-2 lg:hidden" [attr.aria-label]="t().tuJornadaAria">
            @for (k of kpisCortos(); track k.label) {
              <div class="flex min-w-0 flex-col items-center gap-0.5 px-1"><dt class="text-[10px] font-mono font-medium tracking-[0.08em] text-text-tertiary uppercase">{{ k.label }}</dt><dd class="truncate font-mono text-[17px] leading-tight font-bold tabular-nums" [class]="k.color">{{ k.valor }}</dd></div>
            }
          </dl>

          <!-- Figma «Pista · fútbol sala»: los 5 atletas en rombo -->
          <section class="min-w-0" aria-labelledby="pista-titulo">
            <div class="mb-3 flex items-end justify-between gap-3 max-lg:sr-only">
              <h2 id="pista-titulo" class="text-display-xs">{{ t().alineacion }} · {{ atletas().length }}/{{ plazas() }}</h2>
              <p class="hidden text-body-s text-text-tertiary sm:block">{{ t().toca }}</p>
            </div>
            <gr-pista-futsal [titulares]="atletas()" [mercado]="rutaMercado()" [etiqueta]="t().alineacion + ' · ' + atletas().length + '/' + plazas()" (abrir)="abrirJugador($event.atleta, $event.origen)" />
          </section>

          <aside class="flex min-w-0 flex-col gap-4 lg:pt-10">
            <section class="hidden rounded-lg border border-line-subtle bg-bg-card p-5 lg:block" aria-labelledby="jornada-titulo">
              <h2 id="jornada-titulo" class="text-display-2xs">{{ t().tuJornada }}</h2>
              <dl class="mt-4 grid grid-cols-2 gap-4">
                @for (k of kpis(); track k.label) {
                  <div class="flex min-w-0 flex-col gap-1"><dt class="text-meta text-text-tertiary">{{ k.label }}</dt><dd class="truncate font-mono text-[26px] leading-[1.3] font-bold tabular-nums" [class]="k.color">{{ k.valor }}</dd><dd class="truncate text-body-s text-text-tertiary">{{ k.nota }}</dd></div>
                }
              </dl>
            </section>

            <section class="flex items-center gap-3 rounded-lg border border-accent/45 bg-accent-deep/25 p-3 lg:flex-col lg:items-stretch lg:p-5">
              <div class="flex min-w-0 flex-1 flex-col gap-1 lg:gap-3">
              @if (plazasLibres() > 0) {
                <p class="text-label-s text-text-primary lg:text-label-m">{{ t().quedan(plazasLibres(), monedas(saldo() ?? 0)) }}</p>
                <p class="text-body-s text-text-secondary max-lg:line-clamp-1">{{ t().fichaLibres }}</p>
              } @else {
                <p class="text-label-s text-text-primary lg:text-label-m">{{ t().completa(monedas(saldo() ?? 0)) }}</p>
                <p class="text-body-s text-text-secondary max-lg:line-clamp-1">{{ t().vende }}</p>
              }
              </div>
                <a grButton variant="primary" [routerLink]="rutaMercado()" iconRight="arrow-right" class="shrink-0 lg:w-auto lg:self-start">{{ t().irMercado }}</a>
            </section>

            <p class="text-body-s text-text-tertiary max-lg:hidden">{{ t().tocaVender }}</p>
          </aside>
        </div>
      }
    </gr-page>

    @if (seleccionado(); as a) {
      <gr-hoja-jugador [atleta]="a" [detalle]="detalleHoja()" [delta]="delta(a)" [serie]="serieDe(a)" [nulo]="estado.nulo()" [cargando]="operando()" [error]="error()"
        (cerrar)="cerrarJugador()" (vender)="accion(a)" />
    }
  `,
})
export class MiEquipoPage {
  private readonly i18n = inject(I18n);
  protected readonly t = this.i18n.dict(T);
  protected readonly monedas = (v: number | null | undefined) => monedas(v, this.i18n.locale());
  protected readonly store = inject(FantasyStore);
  protected readonly estado = inject(JuegosEstado);
  protected readonly vivo = inject(JuegosEnVivo);
  protected readonly fan = inject(FanSession);
  private readonly juegos = inject(Juegos);

  protected readonly error = signal<string | null>(null);
  /** El atleta de la hoja inferior (por id: si se vende, la hoja se cierra sola). */
  protected readonly idHoja = signal<string | null>(null);
  protected readonly detalleCargado = signal<AtletaDetalle | null>(null);
  protected readonly operando = signal(false);
  /** El elemento que abrió la hoja, para devolverle el foco al cerrar. */
  private origenHoja: HTMLElement | null = null;

  protected readonly equipo = computed(() => this.store.equipo());
  /** Mi sala del día (sin ella no hay alineación). */
  protected readonly sala = computed(() => this.equipo()?.sala ?? null);
  protected readonly saldo = computed(() => this.equipo()?.saldo ?? null);
  protected readonly atletas = computed<AtletaPista[]>(() => this.equipo()?.atletas ?? []);
  protected readonly plazas = computed(() => this.equipo()?.alineacion || this.estado.plantillaMax());
  protected readonly plazasLibres = computed(() => Math.max(0, this.plazas() - this.atletas().length));
  protected readonly rutaMercado = computed(() => this.i18n.path(this.sala() ? `/fantasy/salas/${this.sala()!.id}/mercado` : '/fantasy/mercado'));
  protected readonly seleccionado = computed<AtletaPista | null>(() => this.atletas().find((a) => a.atletaId === this.idHoja()) ?? null);
  protected readonly detalleHoja = computed(() => {
    const id = this.idHoja();
    const cargado = this.detalleCargado();
    return id && cargado && (!cargado.atleta || cargado.atleta.atletaId === id) ? cargado : null;
  });
  /** El marcador (Figma «Marcador»): nota media, puesto, saldo y valor del equipo. */
  protected readonly kpis = computed(() => {
    const e = this.equipo();
    const c = this.store.clas();
    const puesto = c?.miPuesto ?? 0;
    const d = this.t();
    return [
      { label: d.notaMedia, valor: e ? nota2(e.nota) : '—', color: e ? colorNota(e.nota, e.conNota > 0) : 'text-text-tertiary', nota: e ? d.conNota(e.conNota, this.plazas()) : '' },
      { label: d.tuPuesto, valor: puesto > 0 ? d.puesto(puesto) : '—', color: 'text-accent-text', nota: c?.filas.length ? d.deJugadores(c.filas.length) : '' },
      { label: d.saldoFantasy, valor: e ? this.monedas(e.saldo) : '—', color: 'text-info', nota: this.jugandoCaption() },
      { label: d.valorEquipo, valor: e ? this.monedas(e.valor) : '—', color: 'text-text-primary', nota: e ? d.nAtletas(e.atletas.length, !!this.plazasLibres()) : '' },
    ];
  });
  /** La tira móvil: nota, puesto («1.º/2»), saldo y valor compacto. */
  protected readonly kpisCortos = computed(() => {
    const k = this.kpis();
    const e = this.equipo();
    const n = this.store.clas()?.filas.length ?? 0;
    const compacto = (v: number) => new Intl.NumberFormat(this.i18n.locale(), { notation: 'compact', maximumFractionDigits: 2 }).format(v);
    const d = this.i18n.lang() === 'en' ? ['Score', 'Place', 'Balance', 'Value'] : ['Nota', 'Puesto', 'Saldo', 'Valor'];
    return [
      { label: d[0], valor: k[0].valor, color: k[0].color },
      { label: d[1], valor: k[1].valor + (n && k[1].valor !== '—' ? '/' + n : ''), color: k[1].color },
      { label: d[2], valor: e ? compacto(e.saldo) : '—', color: k[2].color },
      { label: d[3], valor: e ? compacto(e.valor) : '—', color: k[3].color },
    ];
  });
  protected readonly jugandoCaption = computed(() => {
    return this.t().jugando + ' GRS Fantasy'; // one game for the whole event (no day)
  });

  constructor() {
    const seo = inject(Seo);
    const cms = inject(Cms);
    const browser = isPlatformBrowser(inject(PLATFORM_ID));
    this.store.salaPedida.set('');
    void inject(PendingTasks).run(async () => {
      await this.estado.cargar();
      await this.store.cargar();
      await applySeo(cms, seo, '/fantasy', this.t().seoTitulo, this.t().seoDesc);
    });
    if (browser) {
      this.vivo.conectar();
      void this.fan.cargar().then(async () => {
        await this.store.cargarEquipo();
        void this.store.cargarClasificacion();
        void this.estado.cargarCartera();
      });
      // Las notas y los fichajes cambian en vivo: se recarga la alineación sin esqueleto.
      effect(() => {
        this.vivo.versionNotas();
        this.vivo.versionSalas();
        this.vivo.version();
        untracked(() => this.recargar());
      });
      inject(DestroyRef).onDestroy(() => {
        this.agrupada.cancelar();
        this.vivo.desconectar();
      });
    }
  }

  private primera = true;
  /** Recarga agrupada: 800 ms de margen y como mucho una cada 3 s (ST3-R1-3). */
  private readonly agrupada = recargaAgrupada(() => {
    if (!this.fan.conSesion()) return;
    void this.store.cargarEquipo();
    void this.store.cargarClasificacion();
  });
  private recargar(): void {
    if (this.primera) {
      this.primera = false;
      return;
    }
    this.agrupada.pedir();
  }

  protected entrar(): void {
    this.fan.abrirAcceso('fantasy', this.i18n.path('/fantasy'));
  }
  protected delta(a: AtletaMercado): number {
    return this.vivo.clausulas().get(a.atletaId)?.pct ?? 0;
  }
  /** La serie de la cláusula para la minigráfica: lo que llega en vivo o, si no, el historial de la ficha. */
  protected serieDe(a: AtletaMercado): number[] {
    const vivo = this.vivo.series().get(a.atletaId);
    if (vivo && vivo.length > 1) return vivo;
    const h = this.detalleHoja()?.clausulas ?? [];
    return [...h].reverse().map((c) => c.clausula);
  }

  protected abrirJugador(a: AtletaMercado, origen?: Event): void {
    this.origenHoja = (origen?.currentTarget as HTMLElement | null) ?? null;
    this.error.set(null);
    this.detalleCargado.set(null);
    this.idHoja.set(a.atletaId);
    void this.store.cargarDetalle(a.atletaId).then(() => {
      if (this.idHoja() === a.atletaId) this.detalleCargado.set(this.store.detalle());
    });
  }
  protected cerrarJugador(): void {
    this.idHoja.set(null);
    const o = this.origenHoja;
    this.origenHoja = null;
    if (o?.isConnected) o.focus();
  }
  /** Vender desde la hoja: si sale bien, la hoja se cierra; si no, el error queda arriba y la hoja abierta. */
  protected async accion(a: AtletaMercado): Promise<void> {
    if (!this.fan.conSesion()) return this.entrar();
    this.operando.set(true);
    this.error.set(null);
    try {
      await this.juegos.fantasyVender(a.atletaId, this.estado.jornadaActual());
      await this.store.cargarEquipo();
      await this.store.cargarClasificacion();
      await this.estado.cargarCartera();
    } catch (e) {
      this.error.set(mensajeError(e));
      if (codigoError(e).startsWith('SESION_FAN')) this.fan.sesionPerdida();
    } finally {
      this.operando.set(false);
    }
    if (!this.error()) this.cerrarJugador();
  }
}
