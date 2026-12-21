// The battle map of a table: an image with a square grid and the tokens of
// the figures. Members move their own tokens (game masters all of them) by
// dragging, by selecting a token and clicking a square, or with the arrow
// keys; game masters upload the image and fit the grid to it.

import { useEffect, useRef, useState, type ChangeEvent, type KeyboardEvent, type PointerEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { removePnpMap, updatePnpFigure, updatePnpMap, uploadPnpMap, type PnpFigure, type PnpMap, type PnpTable } from '../../../api/apps'
import { ConfirmDialog, Dialog } from '../../../components/Dialog'
import { Slider, Switch } from '../../../components/form'
import { Icon } from '../../../components/icons'
import { Button, IconButton } from '../../../components/ui'
import { formatBytes } from '../../../lib/format'
import { useRealtime } from '../../../stores/realtime'
import { toast } from '../../../stores/toasts'
import { useAppAllowed } from '../apps'
import { attempt } from './actions'
import { Token } from './parts'
import { canControl, contrastText, footprint, initials, MAP_ACCEPT, mapCells, MAX_GRID, MAX_MAP_BYTES, MIN_GRID, PNP_APP, PNP_GM } from './rules'
import { loadTable } from './store'

type Cell = { x: number; y: number }
type Grid = Pick<PnpMap, 'grid' | 'offset_x' | 'offset_y'>

const ZOOMS = [1, 1.5, 2, 3]
/** Pointer travel (px) that turns a press on a token into a drag. */
const DRAG_START = 4

export function MapTab({ channelId, table }: { channelId: string; table: PnpTable }) {
  const { t } = useTranslation()
  const gm = useAppAllowed(PNP_APP, PNP_GM)
  const [full, setFull] = useState(false)
  const map = table.map
  const [grid, setGrid] = useGridDraft(channelId, map)

  if (!map) {
    return (
      <div className="flex flex-col items-center gap-3 p-6 text-center">
        <Icon name="map" size={32} className="text-faint" />
        <p className="text-sm text-muted">{t(gm ? 'apps.pnp.map.emptyGm' : 'apps.pnp.map.empty')}</p>
        {gm && <UploadButton channelId={channelId} label={t('apps.pnp.map.upload')} />}
      </div>
    )
  }

  const view = { ...map, ...grid, cols: mapCells(map.width, grid.offset_x, grid.grid), rows: mapCells(map.height, grid.offset_y, grid.grid) }
  return (
    <div className="flex flex-col gap-3 p-3">
      <div className="flex items-center justify-between gap-2">
        <p className="text-xs text-muted">{t('apps.pnp.map.size', { cols: view.cols, rows: view.rows })}</p>
        <Button variant="secondary" className="px-2 py-1 text-xs" onClick={() => setFull(true)}>
          <Icon name="maximize" size={14} />
          {t('apps.pnp.map.fullscreen')}
        </Button>
      </div>
      {!full && <MapBoard channelId={channelId} table={table} map={view} />}
      {gm && <GridSettings channelId={channelId} map={map} grid={grid} onChange={setGrid} />}
      {full && (
        <Dialog title={t('apps.pnp.map.title')} size="full" onClose={() => setFull(false)}>
          <MapBoard channelId={channelId} table={table} map={view} zoomable />
        </Dialog>
      )}
    </div>
  )
}

/**
 * The grid while a game master changes it: shown at once, saved shortly
 * after the last change, and replaced by the server's grid otherwise.
 */
function useGridDraft(channelId: string, map: PnpMap | null): [Grid, (g: Grid) => void] {
  const server: Grid = { grid: map?.grid ?? 70, offset_x: map?.offset_x ?? 0, offset_y: map?.offset_y ?? 0 }
  const [draft, setDraft] = useState<Grid | null>(null)
  useEffect(() => {
    if (!draft) return
    const timer = setTimeout(() => {
      void attempt(() => updatePnpMap(channelId, draft)).then(() => setDraft(null))
    }, 400)
    return () => clearTimeout(timer)
  }, [channelId, draft])
  return [draft ?? server, setDraft]
}

function MapBoard({ channelId, table, map, zoomable = false }: { channelId: string; table: PnpTable; map: PnpMap; zoomable?: boolean }) {
  const { t } = useTranslation()
  const gm = useAppAllowed(PNP_APP, PNP_GM)
  const selfId = useRealtime((s) => s.selfId)
  const [selected, setSelected] = useState<string | null>(null)
  const [zoom, setZoom] = useState(1)
  // Positions sent but not confirmed yet; the next table replaces them.
  const [sent, setSent] = useState<{ table: PnpTable; moves: Record<string, Cell | null> }>({ table, moves: {} })
  const moves = sent.table === table ? sent.moves : {}
  const setMoves = (fn: (m: Record<string, Cell | null>) => Record<string, Cell | null>) =>
    setSent((s) => ({ table, moves: fn(s.table === table ? s.moves : {}) }))

  const figures = table.figures.map((f) => (f.id in moves ? { ...f, pos: moves[f.id] } : f))
  const mine = figures.filter((f) => canControl(f, selfId, gm))
  const current = figures.find((f) => f.id === selected && canControl(f, selfId, gm))
  const unplaced = mine.filter((f) => !f.pos)

  const move = (f: PnpFigure, pos: Cell | null) => {
    if (pos) {
      const size = footprint(f.size)
      pos = { x: clamp(pos.x, 0, Math.max(map.cols - size, 0)), y: clamp(pos.y, 0, Math.max(map.rows - size, 0)) }
      if (f.pos && f.pos.x === pos.x && f.pos.y === pos.y) return
    }
    setMoves((m) => ({ ...m, [f.id]: pos }))
    void attempt(() => updatePnpFigure(channelId, f.id, pos ? { pos } : { off_map: true })).then((ok) => {
      if (!ok) setMoves((m) => Object.fromEntries(Object.entries(m).filter(([id]) => id !== f.id)))
    })
  }

  return (
    <div className="flex min-h-0 flex-col gap-2">
      {zoomable && (
        <div className="flex items-center gap-1">
          <IconButton
            icon="minus"
            size="sm"
            label={t('apps.pnp.map.zoomOut')}
            disabled={zoom === ZOOMS[0]}
            onClick={() => setZoom(ZOOMS[Math.max(ZOOMS.indexOf(zoom) - 1, 0)])}
          />
          <span className="w-12 text-center text-xs tabular-nums text-muted">{Math.round(zoom * 100)} %</span>
          <IconButton
            icon="plus"
            size="sm"
            label={t('apps.pnp.map.zoomIn')}
            disabled={zoom === ZOOMS[ZOOMS.length - 1]}
            onClick={() => setZoom(ZOOMS[Math.min(ZOOMS.indexOf(zoom) + 1, ZOOMS.length - 1)])}
          />
        </div>
      )}
      <div className={zoomable ? 'max-h-[calc(100dvh-15rem)] overflow-auto rounded-lg' : ''}>
        <MapView
          channelId={channelId}
          map={map}
          figures={figures}
          turn={table.combat?.turn ?? null}
          selected={current?.id ?? null}
          canMove={(f) => canControl(f, selfId, gm)}
          onSelect={(id) => setSelected(id === selected ? null : id)}
          onMove={(f, pos) => {
            move(f, pos)
            setSelected(null)
          }}
          onCell={(pos) => {
            if (current) {
              move(current, pos)
              setSelected(null)
            }
          }}
          zoom={zoom}
          fitHeight={zoomable ? '(100dvh - 15rem)' : undefined}
        />
      </div>
      {current ? (
        <div className="flex flex-wrap items-center gap-2 rounded-lg border border-accent bg-accent/10 p-2 text-xs">
          <Token name={current.name} color={current.color} size={22} />
          <span className="min-w-0 flex-1">{t(current.pos ? 'apps.pnp.map.selected' : 'apps.pnp.map.place', { name: current.name })}</span>
          {current.pos && (
            <Button variant="ghost" className="px-2 py-1 text-xs" onClick={() => (move(current, null), setSelected(null))}>
              {t('apps.pnp.map.takeOff')}
            </Button>
          )}
          <Button variant="ghost" className="px-2 py-1 text-xs" onClick={() => setSelected(null)}>
            {t('app.cancel')}
          </Button>
        </div>
      ) : (
        mine.length > 0 && <p className="text-xs text-muted">{t('apps.pnp.map.hint')}</p>
      )}
      {unplaced.length > 0 && (
        <div className="flex flex-col gap-1.5">
          <p className="text-[11px] font-semibold tracking-wide text-muted uppercase">{t('apps.pnp.map.unplaced')}</p>
          <div className="flex flex-wrap gap-1.5">
            {unplaced.map((f) => (
              <button
                key={f.id}
                type="button"
                aria-pressed={selected === f.id}
                onClick={() => setSelected(selected === f.id ? null : f.id)}
                className={`flex items-center gap-1.5 rounded-full border py-0.5 pr-2 pl-0.5 text-xs ${selected === f.id ? 'border-accent bg-accent/10' : 'border-border hover:bg-surface-2'} ${f.hidden ? 'border-dashed' : ''}`}
              >
                <Token name={f.name} color={f.color} size={20} down={f.health === 'down'} />
                {f.name}
              </button>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}

function clamp(n: number, lo: number, hi: number): number {
  return Math.min(Math.max(n, lo), hi)
}

interface MapViewProps {
  channelId: string
  map: PnpMap
  figures: PnpFigure[]
  turn: string | null
  selected: string | null
  canMove: (f: PnpFigure) => boolean
  onSelect: (id: string) => void
  onMove: (f: PnpFigure, pos: Cell) => void
  onCell: (pos: Cell) => void
  zoom: number
  /** Height (CSS) the map fits into at 100 %. */
  fitHeight?: string
}

function MapView({ channelId, map, figures, turn, selected, canMove, onSelect, onMove, onCell, zoom, fitHeight }: MapViewProps) {
  const { t } = useTranslation()
  const boardRef = useRef<HTMLDivElement>(null)
  const drag = useRef<{ id: string; x: number; y: number; moved: boolean } | null>(null)
  const [ghost, setGhost] = useState<{ id: string; cell: Cell } | null>(null)
  const reloaded = useRef(false)

  // The cell under a point of the screen, or null outside the grid.
  const cellAt = (clientX: number, clientY: number): Cell | null => {
    const rect = boardRef.current?.getBoundingClientRect()
    if (!rect || rect.width === 0) return null
    const px = ((clientX - rect.left) / rect.width) * map.width - map.offset_x
    const py = ((clientY - rect.top) / rect.height) * map.height - map.offset_y
    const x = Math.floor(px / map.grid)
    const y = Math.floor(py / map.grid)
    return x < 0 || y < 0 || x >= map.cols || y >= map.rows ? null : { x, y }
  }

  const box = (cell: Cell, size: number) => ({
    left: `${((map.offset_x + cell.x * map.grid) / map.width) * 100}%`,
    top: `${((map.offset_y + cell.y * map.grid) / map.height) * 100}%`,
    width: `${((size * map.grid) / map.width) * 100}%`,
    height: `${((size * map.grid) / map.height) * 100}%`,
  })

  const onPointerDown = (e: PointerEvent<HTMLButtonElement>, f: PnpFigure) => {
    if (!canMove(f) || e.button !== 0) return
    e.currentTarget.setPointerCapture(e.pointerId)
    drag.current = { id: f.id, x: e.clientX, y: e.clientY, moved: false }
  }
  const onPointerMove = (e: PointerEvent<HTMLButtonElement>, f: PnpFigure) => {
    const d = drag.current
    if (!d || d.id !== f.id) return
    if (!d.moved && Math.hypot(e.clientX - d.x, e.clientY - d.y) < DRAG_START) return
    d.moved = true
    const cell = cellAt(e.clientX, e.clientY)
    if (cell) setGhost({ id: f.id, cell })
  }
  const onPointerUp = (e: PointerEvent<HTMLButtonElement>, f: PnpFigure) => {
    const d = drag.current
    if (!d || d.id !== f.id || !d.moved) return
    const cell = cellAt(e.clientX, e.clientY)
    setGhost(null)
    if (cell) onMove(f, cell)
  }
  const onKeyDown = (e: KeyboardEvent<HTMLButtonElement>, f: PnpFigure) => {
    const step = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key]
    if (!step || !f.pos || !canMove(f)) return
    e.preventDefault()
    onMove(f, { x: f.pos.x + step[0], y: f.pos.y + step[1] })
  }

  return (
    <div
      ref={boardRef}
      className="relative mx-auto overflow-hidden rounded-lg bg-surface-3 select-none"
      style={{
        aspectRatio: `${map.width} / ${map.height}`,
        // The large view fits the whole map at 100 %.
        width: fitHeight && zoom === 1 ? `min(100%, calc(${fitHeight} * ${map.width / map.height}))` : `${zoom * 100}%`,
        containerType: 'inline-size',
      }}
      onClick={(e) => {
        if (e.target !== e.currentTarget && !(e.target instanceof SVGElement) && !(e.target instanceof HTMLImageElement)) return
        const cell = cellAt(e.clientX, e.clientY)
        if (cell) onCell(cell)
      }}
    >
      <img
        src={map.url}
        alt={t('apps.pnp.map.image')}
        draggable={false}
        className="absolute inset-0 h-full w-full"
        onError={() => {
          // Signed links expire; fetch the table once for a fresh one.
          if (reloaded.current) return
          reloaded.current = true
          void loadTable(channelId).catch(() => undefined)
        }}
      />
      {map.show_grid && (
        <svg className="absolute inset-0 h-full w-full" viewBox={`0 0 ${map.width} ${map.height}`} preserveAspectRatio="none" aria-hidden="true">
          <defs>
            <pattern id={`pnp-grid-${channelId}`} width={map.grid} height={map.grid} patternUnits="userSpaceOnUse" x={map.offset_x} y={map.offset_y}>
              <path d={`M ${map.grid} 0 L 0 0 0 ${map.grid}`} fill="none" stroke="rgba(0,0,0,0.45)" strokeWidth={1} vectorEffect="non-scaling-stroke" />
            </pattern>
          </defs>
          <rect x={map.offset_x} y={map.offset_y} width={map.width - map.offset_x} height={map.height - map.offset_y} fill={`url(#pnp-grid-${channelId})`} />
        </svg>
      )}
      {ghost && (
        <div
          aria-hidden="true"
          className="pointer-events-none absolute rounded-md border-2 border-dashed border-white bg-white/20"
          style={box(ghost.cell, footprint(figures.find((f) => f.id === ghost.id)?.size ?? 1))}
        />
      )}
      {figures.map((f) => {
        if (!f.pos) return null
        const size = footprint(f.size)
        const movable = canMove(f)
        const label = [f.name, f.hidden ? t('apps.pnp.figures.hiddenShort') : null, t(`apps.pnp.health.${f.health}`)].filter(Boolean).join(', ')
        return (
          <button
            key={f.id}
            type="button"
            title={label}
            aria-label={label}
            aria-pressed={movable ? selected === f.id : undefined}
            onPointerDown={(e) => onPointerDown(e, f)}
            onPointerMove={(e) => onPointerMove(e, f)}
            onPointerUp={(e) => onPointerUp(e, f)}
            onPointerCancel={() => {
              drag.current = null
              setGhost(null)
            }}
            onClick={() => {
              const dragged = drag.current?.moved
              drag.current = null
              if (!dragged && movable) onSelect(f.id)
            }}
            onKeyDown={(e) => onKeyDown(e, f)}
            className={`absolute flex touch-none items-center justify-center ${movable ? 'cursor-grab active:cursor-grabbing' : 'cursor-default'}`}
            style={box(f.pos, size)}
          >
            <span
              className={`flex h-[88%] w-[88%] items-center justify-center rounded-full font-bold shadow-md ring-2 ${
                selected === f.id ? 'ring-white ring-offset-2 ring-offset-accent' : turn === f.id ? 'ring-accent' : 'ring-black/40'
              } ${f.health === 'down' ? 'opacity-60 grayscale' : ''} ${f.hidden ? 'opacity-60 outline-2 outline-white outline-dashed' : ''}`}
              style={{
                background: f.color,
                color: contrastText(f.color),
                fontSize: `${((size * map.grid) / map.width) * 100 * 0.36}cqw`,
              }}
            >
              {initials(f.name)}
            </span>
          </button>
        )
      })}
    </div>
  )
}

function UploadButton({
  channelId,
  label,
  variant = 'primary',
  align = 'center',
}: {
  channelId: string
  label: string
  variant?: 'primary' | 'secondary'
  align?: 'center' | 'start'
}) {
  const { t, i18n } = useTranslation()
  const input = useRef<HTMLInputElement>(null)
  const [progress, setProgress] = useState<number | null>(null)
  const pick = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    if (file.size > MAX_MAP_BYTES) {
      toast('apps.pnp.map.tooLarge', 'error', { max: formatBytes(MAX_MAP_BYTES, i18n.language) })
      return
    }
    setProgress(0)
    await attempt(() => uploadPnpMap(channelId, file, file.name, (loaded, total) => setProgress(total ? loaded / total : 0)))
    setProgress(null)
  }
  return (
    <div className={`flex flex-col gap-1 ${align === 'center' ? 'items-center' : 'items-start'}`}>
      <input ref={input} type="file" accept={MAP_ACCEPT} className="hidden" onChange={(e) => void pick(e)} />
      <Button variant={variant} busy={progress !== null} onClick={() => input.current?.click()}>
        <Icon name="upload" size={16} />
        {progress !== null ? t('apps.pnp.map.uploading', { percent: Math.round(progress * 100) }) : label}
      </Button>
      <p className="text-xs text-faint">{t('apps.pnp.map.formats', { max: formatBytes(MAX_MAP_BYTES, i18n.language) })}</p>
    </div>
  )
}

function GridSettings({ channelId, map, grid, onChange }: { channelId: string; map: PnpMap; grid: Grid; onChange: (g: Grid) => void }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [removing, setRemoving] = useState(false)
  const maxGrid = Math.min(MAX_GRID, Math.max(map.width, map.height))
  return (
    <div className="rounded-lg border border-border">
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className="flex w-full items-center gap-2 p-2 text-left text-sm font-medium">
        <Icon name="sliders" size={16} className="text-muted" />
        <span className="flex-1">{t('apps.pnp.map.settings')}</span>
        <Icon name={open ? 'chevronDown' : 'chevronRight'} size={16} className="text-muted" />
      </button>
      {open && (
        <div className="flex flex-col gap-3 border-t border-border p-3">
          <Slider
            label={t('apps.pnp.map.grid')}
            min={MIN_GRID}
            max={maxGrid}
            value={grid.grid}
            display={t('apps.pnp.map.pixels', { n: grid.grid })}
            onChange={(n) => onChange({ grid: n, offset_x: Math.min(grid.offset_x, n - 1), offset_y: Math.min(grid.offset_y, n - 1) })}
            hint={t('apps.pnp.map.gridHint')}
          />
          <Slider
            label={t('apps.pnp.map.offsetX')}
            min={0}
            max={grid.grid - 1}
            value={grid.offset_x}
            display={t('apps.pnp.map.pixels', { n: grid.offset_x })}
            onChange={(n) => onChange({ ...grid, offset_x: n })}
          />
          <Slider
            label={t('apps.pnp.map.offsetY')}
            min={0}
            max={grid.grid - 1}
            value={grid.offset_y}
            display={t('apps.pnp.map.pixels', { n: grid.offset_y })}
            onChange={(n) => onChange({ ...grid, offset_y: n })}
          />
          <Switch
            label={t('apps.pnp.map.showGrid')}
            checked={map.show_grid}
            onChange={(on) => void attempt(() => updatePnpMap(channelId, { show_grid: on }))}
          />
          <div className="flex flex-wrap items-start justify-between gap-2 border-t border-border pt-3">
            <UploadButton channelId={channelId} label={t('apps.pnp.map.replace')} variant="secondary" align="start" />
            <Button variant="ghost" className="text-danger" onClick={() => setRemoving(true)}>
              <Icon name="trash" size={16} />
              {t('apps.pnp.map.remove')}
            </Button>
          </div>
        </div>
      )}
      {removing && (
        <ConfirmDialog
          title={t('apps.pnp.map.removeTitle')}
          message={t('apps.pnp.map.removeText')}
          confirmLabel={t('apps.pnp.map.remove')}
          onConfirm={() => removePnpMap(channelId)}
          onClose={() => setRemoving(false)}
        />
      )}
    </div>
  )
}
