<script module lang="ts">
  import {
    DEFAULT_MAP_PRESET,
    defaultMapOptions,
    normalizeMapOptions,
    type MapChartType,
    type MapColumn,
    type MapOptions,
  } from './chartMap'

  /** Creates an editable map options draft for a given map chart type. */
  export function mapDraft(
    type: MapChartType,
    saved?: MapOptions | null,
    columns: readonly MapColumn[] = [],
  ): MapOptions {
    const colLetters = columns.map(c => c.column)
    if (!saved) return defaultMapOptions(type, colLetters)
    const normalized = normalizeMapOptions(type, saved)
    const out: MapOptions = {
      ...(normalized.preset ? { preset: normalized.preset } : {}),
      ...(normalized.assetPath ? { assetPath: normalized.assetPath } : {}),
      ...(normalized.assetHash ? { assetHash: normalized.assetHash } : {}),
      ...(normalized.datasetVersion ? { datasetVersion: normalized.datasetVersion } : {}),
      ...(normalized.attribution ? { attribution: normalized.attribution } : {}),
      ...(normalized.license ? { license: normalized.license } : {}),
      ...(normalized.source ? { source: normalized.source } : {}),
      ...(normalized.idProperty ? { idProperty: normalized.idProperty } : {}),
      ...(normalized.nameProperty ? { nameProperty: normalized.nameProperty } : {}),
      projection: normalized.projection || 'equirectangular',
      ...(normalized.centerLon ? { centerLon: normalized.centerLon } : {}),
      ...(normalized.centerLat ? { centerLat: normalized.centerLat } : {}),
      ...(normalized.zoom ? { zoom: normalized.zoom } : {}),
      ...(normalized.width ? { width: normalized.width } : {}),
      ...(normalized.height ? { height: normalized.height } : {}),
      ...(normalized.tolerance ? { tolerance: normalized.tolerance } : {}),
      ...(normalized.scaleMode ? { scaleMode: normalized.scaleMode } : {}),
    }

    if (type === 'geomap') {
      if (!out.preset && !out.assetPath) out.preset = DEFAULT_MAP_PRESET
      out.key = normalized.key || colLetters[0] || ''
      if (normalized.value) out.value = normalized.value
      else if (!normalized.category && colLetters[1] && colLetters[1] !== out.key) out.value = colLetters[1]
      if (normalized.category) out.category = normalized.category
      if (normalized.label) out.label = normalized.label
      if (!out.scaleMode) out.scaleMode = 'continuous'
      return out
    }

    if (type === 'markermap') {
      const hasCoords = !!(normalized.lat || normalized.lon)
      const hasKey = !!normalized.key
      if (hasCoords) {
        out.lat = normalized.lat || colLetters[0] || ''
        out.lon = normalized.lon || colLetters.find(c => c !== out.lat) || ''
      } else if (hasKey) {
        if (!out.preset && !out.assetPath) out.preset = DEFAULT_MAP_PRESET
        out.key = normalized.key
      } else if (colLetters.length >= 2) {
        out.lat = colLetters[0]
        out.lon = colLetters[1]
      } else {
        if (!out.preset && !out.assetPath) out.preset = DEFAULT_MAP_PRESET
        out.key = colLetters[0] || ''
      }
      if (normalized.value) out.value = normalized.value
      if (normalized.category) out.category = normalized.category
      if (normalized.label) out.label = normalized.label
      if (normalized.size) out.size = normalized.size
      if (normalized.clusterRadius) out.clusterRadius = normalized.clusterRadius
      if (!out.scaleMode) out.scaleMode = 'continuous'
      return out
    }

    // arcmap
    const hasCoords = !!(normalized.fromLat || normalized.fromLon || normalized.toLat || normalized.toLon)
    const hasKeys = !!(normalized.fromKey || normalized.toKey)
    if (hasCoords) {
      out.fromLat = normalized.fromLat || colLetters[0] || ''
      out.fromLon = normalized.fromLon || colLetters.find(c => c !== out.fromLat) || ''
      out.toLat = normalized.toLat || colLetters.find(c => c !== out.fromLat && c !== out.fromLon) || ''
      out.toLon = normalized.toLon || colLetters.find(c => c !== out.fromLat && c !== out.fromLon && c !== out.toLat) || ''
    } else if (hasKeys || colLetters.length < 4) {
      if (!out.preset && !out.assetPath) out.preset = DEFAULT_MAP_PRESET
      out.fromKey = normalized.fromKey || colLetters[0] || ''
      out.toKey = normalized.toKey || colLetters.find(c => c !== out.fromKey) || ''
    } else {
      out.fromLat = colLetters[0]
      out.fromLon = colLetters[1]
      out.toLat = colLetters[2]
      out.toLon = colLetters[3]
    }
    if (normalized.weight) out.weight = normalized.weight
    if (normalized.category) out.category = normalized.category
    if (normalized.label) out.label = normalized.label
    if (normalized.directed) out.directed = true
    return out
  }
</script>

<script lang="ts">
  import { Button, Checkbox, Input, Select } from '../ui'
  import {
    DEFAULT_CLUSTER_RADIUS,
    MAP_PRESETS,
    MAX_CLUSTER_RADIUS,
    MAX_MAP_TOLERANCE,
    MAX_MAP_ZOOM,
    lookupMapPreset,
    validateMapAssetPath,
    type MapSummary,
  } from './chartMap'

  let {
    type,
    columns,
    summary = null,
    draft = $bindable(),
  }: {
    type: MapChartType
    columns: readonly MapColumn[]
    summary?: MapSummary | null
    draft: MapOptions
  } = $props()

  const colLetters = $derived(columns.map(c => c.column))

  type GeoSourceMode = 'preset' | 'asset' | 'none'
  const geoSourceMode = $derived<GeoSourceMode>(
    draft.assetPath !== undefined && !draft.preset
      ? 'asset'
      : draft.preset
        ? 'preset'
        : type === 'geomap'
          ? 'preset'
          : 'none',
  )

  const markerMode = $derived<'coords' | 'key'>(draft.key && !draft.lat && !draft.lon ? 'key' : 'coords')
  const arcMode = $derived<'keys' | 'coords'>(
    draft.fromLat || draft.fromLon || draft.toLat || draft.toLon ? 'coords' : 'keys',
  )
  const requiresGeometry = $derived(
    type === 'geomap' ||
      (type === 'markermap' && markerMode === 'key') ||
      (type === 'arcmap' && arcMode === 'keys'),
  )

  const selectedPreset = $derived(lookupMapPreset(draft.preset))
  const assetPathError = $derived(draft.assetPath ? validateMapAssetPath(draft.assetPath) : '')
  const resolvedHash = $derived(summary?.assetHash || selectedPreset?.assetHash || draft.assetHash || '')

  const usedCols = $derived.by(() => {
    const used = new Set<string>()
    const keys: (keyof MapOptions)[] =
      type === 'geomap'
        ? ['key', 'value', 'category', 'label']
        : type === 'markermap'
          ? markerMode === 'key'
            ? ['key', 'value', 'category', 'label', 'size']
            : ['lat', 'lon', 'value', 'category', 'label', 'size']
          : arcMode === 'keys'
            ? ['fromKey', 'toKey', 'weight', 'category', 'label']
            : ['fromLat', 'fromLon', 'toLat', 'toLon', 'weight', 'category', 'label']
    for (const k of keys) {
      const v = draft[k]
      if (typeof v === 'string' && v) used.add(v)
    }
    return used
  })

  function setGeoSource(mode: GeoSourceMode) {
    const next = { ...draft }
    if (mode === 'preset') {
      next.preset = draft.preset || DEFAULT_MAP_PRESET
      delete next.assetPath
      delete next.assetHash
      delete next.idProperty
      delete next.nameProperty
    } else if (mode === 'asset') {
      delete next.preset
      next.assetPath = draft.assetPath ?? ''
    } else {
      delete next.preset
      delete next.assetPath
      delete next.assetHash
      delete next.idProperty
      delete next.nameProperty
    }
    draft = next
  }

  function setPreset(id: string) {
    const next = { ...draft, preset: id }
    delete next.assetPath
    delete next.assetHash
    draft = next
  }

  function setTextField(
    field: 'assetPath' | 'assetHash' | 'idProperty' | 'nameProperty' | 'attribution' | 'license' | 'datasetVersion' | 'source',
    value: string,
  ) {
    const next = { ...draft }
    const trimmed = value.trim()
    if (field === 'assetPath') {
      delete next.preset
      next.assetPath = trimmed
    } else if (!trimmed) {
      delete next[field]
    } else {
      next[field] = trimmed
    }
    draft = next
  }

  function setRole(
    role: 'key' | 'value' | 'category' | 'label' | 'lat' | 'lon' | 'size' | 'fromKey' | 'toKey' | 'fromLat' | 'fromLon' | 'toLat' | 'toLon' | 'weight',
    value: string,
  ) {
    const next = { ...draft }
    if (!value) delete next[role]
    else next[role] = value
    draft = next
  }

  function setMarkerMode(mode: 'coords' | 'key') {
    const next = { ...draft }
    if (mode === 'coords') {
      delete next.key
      next.lat = next.lat || colLetters[0] || ''
      next.lon = next.lon || colLetters.find(c => c !== next.lat) || ''
    } else {
      delete next.lat
      delete next.lon
      if (!next.preset && !next.assetPath) next.preset = DEFAULT_MAP_PRESET
      next.key = next.key || colLetters[0] || ''
    }
    draft = next
  }

  function setArcMode(mode: 'keys' | 'coords') {
    const next = { ...draft }
    if (mode === 'keys') {
      delete next.fromLat
      delete next.fromLon
      delete next.toLat
      delete next.toLon
      if (!next.preset && !next.assetPath) next.preset = DEFAULT_MAP_PRESET
      next.fromKey = next.fromKey || colLetters[0] || ''
      next.toKey = next.toKey || colLetters.find(c => c !== next.fromKey) || ''
    } else {
      delete next.fromKey
      delete next.toKey
      next.fromLat = next.fromLat || colLetters[0] || ''
      next.fromLon = next.fromLon || colLetters.find(c => c !== next.fromLat) || ''
      next.toLat = next.toLat || colLetters.find(c => c !== next.fromLat && c !== next.fromLon) || ''
      next.toLon = next.toLon || colLetters.find(c => c !== next.fromLat && c !== next.fromLon && c !== next.toLat) || ''
    }
    draft = next
  }

  function setNumber(
    field: 'zoom' | 'centerLon' | 'centerLat' | 'tolerance' | 'clusterRadius',
    raw: string,
    min: number,
    max: number,
  ) {
    const next = { ...draft }
    if (!raw.trim()) {
      delete next[field]
    } else {
      const n = Number(raw)
      if (Number.isFinite(n)) {
        const clamped = Math.max(min, Math.min(max, n))
        if (clamped === 0) delete next[field]
        else next[field] = Math.round(clamped * 10000) / 10000
      }
    }
    draft = next
  }

  function stepZoom(delta: number) {
    const cur = draft.zoom ?? 0
    const nextZoom = Math.max(0, Math.min(MAX_MAP_ZOOM, Math.round((cur + delta) * 10) / 10))
    const next = { ...draft }
    if (nextZoom === 0) delete next.zoom
    else next.zoom = nextZoom
    draft = next
  }

  function resetCamera() {
    const next = { ...draft }
    delete next.zoom
    delete next.centerLon
    delete next.centerLat
    draft = next
  }

  let metadataOpen = $state(false)
</script>

<div class="map-fields">
  <div class="section">
    <span class="section-label">Offline geometry</span>
    <div class="mode-row" role="group" aria-label="Geometry source">
      <Button variant="ghost" size="sm"
        aria-pressed={geoSourceMode === 'preset'}
        onclick={() => setGeoSource('preset')}
      >Offline preset</Button>
      <Button variant="ghost" size="sm"
        aria-pressed={geoSourceMode === 'asset'}
        onclick={() => setGeoSource('asset')}
      >Local GeoJSON</Button>
      {#if !requiresGeometry}
        <Button variant="ghost" size="sm"
          aria-pressed={geoSourceMode === 'none'}
          onclick={() => setGeoSource('none')}
        >None</Button>
      {/if}
    </div>

    {#if geoSourceMode === 'preset'}
      <label class="stack">Preset
        <Select aria-label="Offline map preset" value={draft.preset || DEFAULT_MAP_PRESET} onchange={e => setPreset(e.currentTarget.value)}>
          {#each MAP_PRESETS as preset (preset.id)}
            <option value={preset.id}>{preset.name}</option>
          {/each}
        </Select>
      </label>
      {#if selectedPreset}
        <div class="provenance" data-selectable>
          <span><strong>{selectedPreset.id}</strong> · v{selectedPreset.datasetVersion} · {selectedPreset.featureCount} features</span>
          <span class="muted">{selectedPreset.license}</span>
          <span class="hash" dir="ltr" title={selectedPreset.assetHash}>SHA-256 {selectedPreset.assetHash.slice(0, 16)}…</span>
        </div>
      {/if}
    {:else if geoSourceMode === 'asset'}
      <label class="stack">Project GeoJSON path
        <Input
          dir="ltr"
          aria-label="Local GeoJSON asset path"
          placeholder="maps/regions.geojson"
          value={draft.assetPath ?? ''}
          onchange={e => setTextField('assetPath', e.currentTarget.value)}
        />
      </label>
      {#if assetPathError}
        <p class="field-error" role="alert">{assetPathError}</p>
      {:else}
        <p class="hint">Project-relative .geojson or .json file (max 8 MiB, strictly offline).</p>
      {/if}
      <div class="pair">
        <label class="stack">ID property
          <Input dir="ltr" aria-label="GeoJSON ID property" placeholder="Feature id" value={draft.idProperty ?? ''} onchange={e => setTextField('idProperty', e.currentTarget.value)} />
        </label>
        <label class="stack">Name property
          <Input dir="ltr" aria-label="GeoJSON Name property" placeholder="name" value={draft.nameProperty ?? ''} onchange={e => setTextField('nameProperty', e.currentTarget.value)} />
        </label>
      </div>
      <details class="meta-details" bind:open={metadataOpen}>
        <summary>Attribution, license &amp; SHA-256</summary>
        <div class="meta-body">
          <label class="stack">Attribution
            <Input dir="auto" aria-label="Dataset attribution" placeholder="Required source credit" value={draft.attribution ?? ''} onchange={e => setTextField('attribution', e.currentTarget.value)} />
          </label>
          <div class="pair">
            <label class="stack">License
              <Input dir="auto" aria-label="Dataset license" placeholder="e.g. CC-BY-4.0" value={draft.license ?? ''} onchange={e => setTextField('license', e.currentTarget.value)} />
            </label>
            <label class="stack">Dataset version
              <Input dir="ltr" aria-label="Dataset version" placeholder="1" value={draft.datasetVersion ?? ''} onchange={e => setTextField('datasetVersion', e.currentTarget.value)} />
            </label>
          </div>
          <label class="stack">SHA-256 hash (optional pin)
            <Input dir="ltr" aria-label="Asset SHA-256 hash" placeholder={resolvedHash || '64-char hex digest'} value={draft.assetHash ?? ''} onchange={e => setTextField('assetHash', e.currentTarget.value)} />
          </label>
          {#if resolvedHash && !draft.assetHash}
            <span class="hash" dir="ltr" title={resolvedHash} data-selectable>Verified SHA-256 {resolvedHash.slice(0, 20)}…</span>
          {/if}
        </div>
      </details>
    {/if}
  </div>

  <div class="section">
    <span class="section-label">Column roles</span>

    {#if type === 'geomap'}
      <p class="hint">Exact key match (case-sensitive, leading zeros preserved). Blank cells stay missing; 0 stays zero.</p>
      <label class="role">Key
        <Select aria-label="Region key column" value={draft.key ?? ''} onchange={e => setRole('key', e.currentTarget.value)}>
          <option value="">Choose column…</option>
          {#if draft.key && !colLetters.includes(draft.key)}
            <option value={draft.key} disabled>Outside range · {draft.key}</option>
          {/if}
          {#each columns as field (field.column)}
            <option value={field.column} disabled={draft.key !== field.column && usedCols.has(field.column)}>
              {field.column} · {field.name}
            </option>
          {/each}
        </Select>
      </label>
      <label class="role">Value
        <Select aria-label="Value column" value={draft.value ?? ''} onchange={e => setRole('value', e.currentTarget.value)}>
          <option value="">None</option>
          {#if draft.value && !colLetters.includes(draft.value)}
            <option value={draft.value} disabled>Outside range · {draft.value}</option>
          {/if}
          {#each columns as field (field.column)}
            <option value={field.column} disabled={draft.value !== field.column && usedCols.has(field.column)}>
              {field.column} · {field.name}
            </option>
          {/each}
        </Select>
      </label>
      <label class="role">Category
        <Select aria-label="Category column" value={draft.category ?? ''} onchange={e => setRole('category', e.currentTarget.value)}>
          <option value="">None</option>
          {#if draft.category && !colLetters.includes(draft.category)}
            <option value={draft.category} disabled>Outside range · {draft.category}</option>
          {/if}
          {#each columns as field (field.column)}
            <option value={field.column} disabled={draft.category !== field.column && usedCols.has(field.column)}>
              {field.column} · {field.name}
            </option>
          {/each}
        </Select>
      </label>
      <label class="role">Label
        <Select aria-label="Label column" value={draft.label ?? ''} onchange={e => setRole('label', e.currentTarget.value)}>
          <option value="">Use feature name</option>
          {#if draft.label && !colLetters.includes(draft.label)}
            <option value={draft.label} disabled>Outside range · {draft.label}</option>
          {/if}
          {#each columns as field (field.column)}
            <option value={field.column} disabled={draft.label !== field.column && usedCols.has(field.column)}>
              {field.column} · {field.name}
            </option>
          {/each}
        </Select>
      </label>
    {:else if type === 'markermap'}
      <div class="mode-row" role="group" aria-label="Marker placement mode">
        <Button variant="ghost" size="sm" aria-pressed={markerMode === 'coords'} onclick={() => setMarkerMode('coords')}>Lat / Lon</Button>
        <Button variant="ghost" size="sm" aria-pressed={markerMode === 'key'} onclick={() => setMarkerMode('key')}>Region key</Button>
      </div>
      {#if markerMode === 'coords'}
        <div class="pair">
          <label class="stack">Latitude
            <Select aria-label="Latitude column" value={draft.lat ?? ''} onchange={e => setRole('lat', e.currentTarget.value)}>
              <option value="">Choose…</option>
              {#if draft.lat && !colLetters.includes(draft.lat)}
                <option value={draft.lat} disabled>Outside · {draft.lat}</option>
              {/if}
              {#each columns as field (field.column)}
                <option value={field.column} disabled={draft.lat !== field.column && usedCols.has(field.column)}>
                  {field.column} · {field.name}
                </option>
              {/each}
            </Select>
          </label>
          <label class="stack">Longitude
            <Select aria-label="Longitude column" value={draft.lon ?? ''} onchange={e => setRole('lon', e.currentTarget.value)}>
              <option value="">Choose…</option>
              {#if draft.lon && !colLetters.includes(draft.lon)}
                <option value={draft.lon} disabled>Outside · {draft.lon}</option>
              {/if}
              {#each columns as field (field.column)}
                <option value={field.column} disabled={draft.lon !== field.column && usedCols.has(field.column)}>
                  {field.column} · {field.name}
                </option>
              {/each}
            </Select>
          </label>
        </div>
      {:else}
        <label class="role">Key
          <Select aria-label="Marker region key column" value={draft.key ?? ''} onchange={e => setRole('key', e.currentTarget.value)}>
            <option value="">Choose column…</option>
            {#if draft.key && !colLetters.includes(draft.key)}
              <option value={draft.key} disabled>Outside range · {draft.key}</option>
            {/if}
            {#each columns as field (field.column)}
              <option value={field.column} disabled={draft.key !== field.column && usedCols.has(field.column)}>
                {field.column} · {field.name}
              </option>
            {/each}
          </Select>
        </label>
      {/if}
      <label class="role">Value
        <Select aria-label="Marker value column" value={draft.value ?? ''} onchange={e => setRole('value', e.currentTarget.value)}>
          <option value="">None</option>
          {#each columns as field (field.column)}
            <option value={field.column} disabled={draft.value !== field.column && usedCols.has(field.column)}>
              {field.column} · {field.name}
            </option>
          {/each}
        </Select>
      </label>
      <label class="role">Size
        <Select aria-label="Marker size column" value={draft.size ?? ''} onchange={e => setRole('size', e.currentTarget.value)}>
          <option value="">Fixed</option>
          {#each columns as field (field.column)}
            <option value={field.column} disabled={draft.size !== field.column && usedCols.has(field.column)}>
              {field.column} · {field.name}
            </option>
          {/each}
        </Select>
      </label>
      <label class="role">Label
        <Select aria-label="Marker label column" value={draft.label ?? ''} onchange={e => setRole('label', e.currentTarget.value)}>
          <option value="">Coordinates / name</option>
          {#each columns as field (field.column)}
            <option value={field.column} disabled={draft.label !== field.column && usedCols.has(field.column)}>
              {field.column} · {field.name}
            </option>
          {/each}
        </Select>
      </label>
      <label class="role">Cluster px
        <Input
          type="number"
          dir="ltr"
          aria-label="Cluster radius in pixels"
          min="0"
          max={MAX_CLUSTER_RADIUS}
          step="1"
          placeholder={String(DEFAULT_CLUSTER_RADIUS)}
          value={draft.clusterRadius ?? ''}
          onchange={e => setNumber('clusterRadius', e.currentTarget.value, 0, MAX_CLUSTER_RADIUS)}
        />
      </label>
    {:else}
      <div class="mode-row" role="group" aria-label="Arc endpoint mode">
        <Button variant="ghost" size="sm" aria-pressed={arcMode === 'keys'} onclick={() => setArcMode('keys')}>From / To keys</Button>
        <Button variant="ghost" size="sm" aria-pressed={arcMode === 'coords'} onclick={() => setArcMode('coords')}>Lat / Lon</Button>
      </div>
      {#if arcMode === 'keys'}
        <div class="pair">
          <label class="stack">From key
            <Select aria-label="From key column" value={draft.fromKey ?? ''} onchange={e => setRole('fromKey', e.currentTarget.value)}>
              <option value="">Choose…</option>
              {#if draft.fromKey && !colLetters.includes(draft.fromKey)}
                <option value={draft.fromKey} disabled>Outside · {draft.fromKey}</option>
              {/if}
              {#each columns as field (field.column)}
                <option value={field.column} disabled={draft.fromKey !== field.column && usedCols.has(field.column)}>
                  {field.column} · {field.name}
                </option>
              {/each}
            </Select>
          </label>
          <label class="stack">To key
            <Select aria-label="To key column" value={draft.toKey ?? ''} onchange={e => setRole('toKey', e.currentTarget.value)}>
              <option value="">Choose…</option>
              {#if draft.toKey && !colLetters.includes(draft.toKey)}
                <option value={draft.toKey} disabled>Outside · {draft.toKey}</option>
              {/if}
              {#each columns as field (field.column)}
                <option value={field.column} disabled={draft.toKey !== field.column && usedCols.has(field.column)}>
                  {field.column} · {field.name}
                </option>
              {/each}
            </Select>
          </label>
        </div>
      {:else}
        <div class="pair">
          <label class="stack">From lat
            <Select aria-label="From latitude column" value={draft.fromLat ?? ''} onchange={e => setRole('fromLat', e.currentTarget.value)}>
              <option value="">Choose…</option>
              {#each columns as field (field.column)}
                <option value={field.column} disabled={draft.fromLat !== field.column && usedCols.has(field.column)}>
                  {field.column} · {field.name}
                </option>
              {/each}
            </Select>
          </label>
          <label class="stack">From lon
            <Select aria-label="From longitude column" value={draft.fromLon ?? ''} onchange={e => setRole('fromLon', e.currentTarget.value)}>
              <option value="">Choose…</option>
              {#each columns as field (field.column)}
                <option value={field.column} disabled={draft.fromLon !== field.column && usedCols.has(field.column)}>
                  {field.column} · {field.name}
                </option>
              {/each}
            </Select>
          </label>
        </div>
        <div class="pair">
          <label class="stack">To lat
            <Select aria-label="To latitude column" value={draft.toLat ?? ''} onchange={e => setRole('toLat', e.currentTarget.value)}>
              <option value="">Choose…</option>
              {#each columns as field (field.column)}
                <option value={field.column} disabled={draft.toLat !== field.column && usedCols.has(field.column)}>
                  {field.column} · {field.name}
                </option>
              {/each}
            </Select>
          </label>
          <label class="stack">To lon
            <Select aria-label="To longitude column" value={draft.toLon ?? ''} onchange={e => setRole('toLon', e.currentTarget.value)}>
              <option value="">Choose…</option>
              {#each columns as field (field.column)}
                <option value={field.column} disabled={draft.toLon !== field.column && usedCols.has(field.column)}>
                  {field.column} · {field.name}
                </option>
              {/each}
            </Select>
          </label>
        </div>
      {/if}
      <label class="role">Weight
        <Select aria-label="Arc weight column" value={draft.weight ?? ''} onchange={e => setRole('weight', e.currentTarget.value)}>
          <option value="">Equal weight (1)</option>
          {#each columns as field (field.column)}
            <option value={field.column} disabled={draft.weight !== field.column && usedCols.has(field.column)}>
              {field.column} · {field.name}
            </option>
          {/each}
        </Select>
      </label>
      <label class="role">Label
        <Select aria-label="Arc label column" value={draft.label ?? ''} onchange={e => setRole('label', e.currentTarget.value)}>
          <option value="">None</option>
          {#each columns as field (field.column)}
            <option value={field.column} disabled={draft.label !== field.column && usedCols.has(field.column)}>
              {field.column} · {field.name}
            </option>
          {/each}
        </Select>
      </label>
      <label class="check">
        <Checkbox
          checked={!!draft.directed}
          onchange={e => { draft = { ...draft, directed: e.currentTarget.checked || undefined } }}
        />
        Directed arrowheads
      </label>
    {/if}
  </div>

  <div class="section">
    <span class="section-label">Camera &amp; projection</span>
    <div class="pair">
      <label class="stack">Projection
        <Select
          aria-label="Map projection"
          value={draft.projection || 'equirectangular'}
          onchange={e => { draft = { ...draft, projection: e.currentTarget.value } }}
        >
          <option value="equirectangular">Equirectangular</option>
          <option value="mercator">Mercator</option>
        </Select>
      </label>
      <label class="stack">Scale mode
        <Select
          aria-label="Color scale mode"
          value={draft.scaleMode || 'continuous'}
          onchange={e => { draft = { ...draft, scaleMode: e.currentTarget.value } }}
        >
          <option value="continuous">Continuous</option>
          <option value="diverging">Diverging</option>
          <option value="categorical">Categorical</option>
        </Select>
      </label>
    </div>

    <div class="zoom-row">
      <label class="stack zoom-input">Zoom (0–22)
        <Input
          type="number"
          dir="ltr"
          aria-label="Map zoom level"
          min="0"
          max={MAX_MAP_ZOOM}
          step="0.5"
          placeholder="0"
          value={draft.zoom ?? 0}
          onchange={e => setNumber('zoom', e.currentTarget.value, 0, MAX_MAP_ZOOM)}
        />
      </label>
      <div class="zoom-btns" role="group" aria-label="Quick camera zoom">
        <Button variant="ghost" size="sm" aria-label="Zoom out" disabled={(draft.zoom ?? 0) <= 0} onclick={() => stepZoom(-1)}>−</Button>
        <Button variant="ghost" size="sm" aria-label="Zoom in" disabled={(draft.zoom ?? 0) >= MAX_MAP_ZOOM} onclick={() => stepZoom(1)}>+</Button>
        <Button variant="ghost" size="sm" onclick={resetCamera}>Reset</Button>
      </div>
    </div>

    <div class="pair">
      <label class="stack">Center lon
        <Input
          type="number"
          dir="ltr"
          aria-label="Center longitude"
          min="-180"
          max="180"
          step="0.5"
          placeholder="0"
          value={draft.centerLon ?? 0}
          onchange={e => setNumber('centerLon', e.currentTarget.value, -180, 180)}
        />
      </label>
      <label class="stack">Center lat
        <Input
          type="number"
          dir="ltr"
          aria-label="Center latitude"
          min="-90"
          max="90"
          step="0.5"
          placeholder="0"
          value={draft.centerLat ?? 0}
          onchange={e => setNumber('centerLat', e.currentTarget.value, -90, 90)}
        />
      </label>
    </div>

    <label class="stack">Simplification tolerance (px)
      <Input
        type="number"
        dir="ltr"
        aria-label="Simplification tolerance in pixels"
        min="0"
        max={MAX_MAP_TOLERANCE}
        step="0.25"
        placeholder="0"
        value={draft.tolerance ?? 0}
        onchange={e => setNumber('tolerance', e.currentTarget.value, 0, MAX_MAP_TOLERANCE)}
      />
    </label>
    <p class="hint">0 preserves exact shared borders. Higher values (up to 8 px) simplify dense polygons.</p>
  </div>
</div>

<style>
  .map-fields { display: grid; gap: 12px; grid-template-columns: minmax(0, 1fr); min-inline-size: 0; font-size: var(--fs-12); }
  .section { display: grid; gap: 8px; padding-block-start: 8px; border-block-start: 1px solid var(--line); min-inline-size: 0; }
  .section-label { font-weight: 600; color: var(--ink); font-size: var(--fs-12); }
  .hint { margin: 0; color: var(--muted); line-height: 1.4; }
  .field-error { margin: 0; color: var(--warning); line-height: 1.4; }
  .mode-row { display: flex; flex-wrap: wrap; gap: 4px; }
  .mode-row :global(button[aria-pressed='true']) { background: var(--selection); color: var(--accent); font-weight: 600; }
  .role { display: grid; grid-template-columns: 4.8rem minmax(0, 1fr); gap: 6px; align-items: center; color: var(--muted); font-weight: 500; }
  .stack { display: grid; gap: 4px; min-inline-size: 0; color: var(--muted); font-weight: 500; }
  .pair { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
  .map-fields :global(select), .map-fields :global(input:not([type='checkbox'])) {
    inline-size: 100%; min-inline-size: 0; min-block-size: var(--h-control);
    border-color: var(--bezel); font-variant-numeric: tabular-nums;
  }
  .check { display: flex; align-items: center; gap: 6px; color: var(--ink); font-weight: 500; }
  .check :global(input) { inline-size: auto; min-block-size: 0; }
  .provenance {
    display: grid; gap: 2px; padding: 7px 9px;
    border-radius: var(--r-control); background: var(--surface);
    color: var(--ink); font-size: var(--fs-11); line-height: 1.4;
  }
  .provenance .muted { color: var(--muted); }
  .hash { font-family: var(--mono-font); font-size: var(--fs-11); color: var(--muted); }
  .meta-details { min-inline-size: 0; }
  .meta-details summary { cursor: pointer; font-weight: 500; color: var(--accent); }
  .meta-details summary:focus-visible, .map-fields :global(button:focus-visible) { text-decoration: underline; }
  .meta-body { display: grid; gap: 8px; margin-block-start: 6px; }
  .zoom-row { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 6px; }
  .zoom-input { flex: 1 1 6rem; }
  .zoom-btns { display: flex; gap: 4px; align-items: center; }
</style>
