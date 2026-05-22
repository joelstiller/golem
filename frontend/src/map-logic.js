// Pure mapping logic — no DOM dependencies. Imported by main.js and test files.

export const DIR_ABBREV = {
  north: 'n', south: 's', east: 'e', west: 'w',
  up: 'u', down: 'd',
}

export const OPPOSITE = {
  north: 'south', south: 'north', east: 'west', west: 'east',
  up: 'down', down: 'up',
}

// Grid vectors for 2D canvas layout (up/down collapse to north/south).
export const DIR_VEC = {
  north: [0, -1], south: [0, 1], east: [1, 0], west: [-1, 0],
  up: [0, -2], down: [0, 2],
}

export const ZONE_DIR_VEC = {
  north: [0, -1], south: [0, 1], east: [1, 0], west: [-1, 0],
  up: [0, -1], down: [0, 1],
}

// Pick the best direction from dirs[] to reach destID from id.
// Prefers the direction whose opposite in destRoom confirms the connection back.
// Falls back to dirs[0] if no confirmed direction exists (unresolved exits).
function pickBestDir(dirs, rooms, destID, id) {
  if (dirs.length === 1) return dirs[0]
  const destRoom = rooms[destID]
  if (!destRoom) return dirs[0]
  const match = dirs.find(d => {
    const opp = OPPOSITE[d.replace(/-\w+$/, '')]
    return opp && destRoom.exits[opp] === id
  })
  return match ?? dirs[0]
}

// ── Fastwalk ──────────────────────────────────────────────────────────────────

/**
 * Parse a compact direction string like "s7e10n2wn" into an array of direction
 * abbreviations. Returns null if the string isn't a valid fastwalk sequence.
 * Format: optional count then direction, e.g. "7e" = east 7 times, "n" = north once.
 * Requires at least one digit to avoid collisions with normal MUD words.
 */
export function parseFastwalk(str) {
  str = str.toLowerCase().trim()
  if (!str || !/\d/.test(str)) return null
  if (!/^(?:\d*[nsewud])+$/.test(str)) return null
  const dirs = []
  const token = /(\d*)([nsewud])/g
  let m
  while ((m = token.exec(str)) !== null) {
    const count = m[1] ? parseInt(m[1]) : 1
    const dir   = m[2]
    for (let j = 0; j < count; j++) dirs.push(dir)
  }
  return dirs.length ? dirs : null
}

// ── Reverse-edge helpers ──────────────────────────────────────────────────────

/**
 * Build a map of destID → [{fromID, revDir}] from all recorded exits.
 * Allows BFS and layout to traverse edges in both directions even when the
 * mapper hasn't explicitly recorded the return exit yet.
 */
export function buildReverseEdgeMap(rooms) {
  const rev = {}
  for (const [idStr, room] of Object.entries(rooms)) {
    const fromID = parseInt(idStr)
    for (const [dir, destID] of Object.entries(room.exits)) {
      if (!destID) continue
      const revDir = OPPOSITE[dir.replace(/-\w+$/, '')]
      if (!revDir) continue
      if (!rev[destID]) rev[destID] = []
      rev[destID].push({ fromID, revDir })
    }
  }
  return rev
}

// ── Pathfinding ───────────────────────────────────────────────────────────────

// Exit directions that are never used for click-walk pathfinding.
// "enter portal" is a mage ability whose destination changes with each cast;
// including it creates false shortcuts across the world map.
export const BFS_SKIP_EXITS = new Set(['enter portal'])

/**
 * BFS shortest path from fromID to toID through the room graph.
 * rooms: { [id]: { exits: { [dir]: destID } } }
 * Returns an array of direction strings, or null if no path exists.
 *
 * Uses only confirmed forward exits (non-zero destinations). Unresolved exits
 * (dest = 0) and reverse-edge inferences are intentionally excluded: sending a
 * direction that the MUD hasn't confirmed leads somewhere specific would move
 * the player to the wrong room.
 *
 * When a room has multiple exits leading to the same destination (a mapper
 * artifact), the exit consistent with the destination's reverse exit is
 * preferred.
 */
export function bfsPath(rooms, fromID, toID) {
  const queue = [{ id: fromID, path: [] }]
  const seen  = new Set([fromID])
  while (queue.length) {
    const { id, path } = queue.shift()
    if (id === toID) return path
    const room = rooms[id]
    if (!room) continue

    // Deduplicate exits by destination, prefer reverse-consistent direction.
    const exitsByDest = {}
    for (const [dir, destID] of Object.entries(room.exits)) {
      if (!destID) continue
      if (BFS_SKIP_EXITS.has(dir)) continue
      if (!exitsByDest[destID]) exitsByDest[destID] = []
      exitsByDest[destID].push(dir)
    }
    for (const [destIDStr, dirs] of Object.entries(exitsByDest)) {
      const destID = parseInt(destIDStr)
      if (seen.has(destID)) continue
      seen.add(destID)
      queue.push({ id: destID, path: [...path, pickBestDir(dirs, rooms, destID, id)] })
    }
  }
  return null
}

// ── Zone graph layout ─────────────────────────────────────────────────────────

/**
 * Build zone adjacency and choose a dominant direction between each pair of
 * connected zones based on the actual exit directions between their rooms.
 *
 * Returns { adj, dirVotes, counts }
 *   adj:      { zoneID → Set<zoneID> }
 *   dirVotes: { "fromZone,toZone" → { "dx,dy" → voteCount } }
 *   counts:   { zoneID → roomCount }
 */
export function buildZoneGraph(rooms) {
  const adj = {}, counts = {}, dirVotes = {}

  for (const room of Object.values(rooms)) {
    const zid = room.zone_id
    if (!adj[zid]) { adj[zid] = new Set(); counts[zid] = 0 }
    counts[zid]++

    // Deduplicate exits by destination within this room.
    const exitsByDest = {}
    for (const [dir, destID] of Object.entries(room.exits)) {
      if (!destID || !rooms[destID]) continue
      if (!exitsByDest[destID]) exitsByDest[destID] = []
      exitsByDest[destID].push(dir)
    }

    for (const [destIDStr, dirs] of Object.entries(exitsByDest)) {
      const destID = parseInt(destIDStr)
      const dz = rooms[destID].zone_id
      if (dz === zid) continue

      adj[zid].add(dz)
      if (!adj[dz]) { adj[dz] = new Set(); counts[dz] = 0 }
      adj[dz].add(zid)

      const bestDir = pickBestDir(dirs, rooms, destID, room.id)

      const vec = ZONE_DIR_VEC[bestDir.replace(/-\w+$/, '')]
      if (vec) {
        // Forward vote: zid → dz
        const dk = `${zid},${dz}`
        if (!dirVotes[dk]) dirVotes[dk] = {}
        dirVotes[dk][vec.join(',')] = (dirVotes[dk][vec.join(',')] || 0) + 1

        // Inverse vote: dz → zid, so the layout works from either zone as start.
        // This ensures dominantDir(dz, zid) never returns null just because
        // no room in dz has recorded a forward exit back to zid yet.
        const invDk = `${dz},${zid}`
        const invVk = `${-vec[0]},${-vec[1]}`
        if (!dirVotes[invDk]) dirVotes[invDk] = {}
        dirVotes[invDk][invVk] = (dirVotes[invDk][invVk] || 0) + 1
      }
    }
  }

  return { adj, dirVotes, counts }
}

/**
 * Choose the most-voted direction vector between two zones.
 * Returns [dx, dy] or null.
 */
export function dominantDir(dirVotes, fromZ, toZ) {
  const votes = dirVotes[`${fromZ},${toZ}`]
  if (!votes) return null
  let best = null, bestN = 0
  for (const [vk, n] of Object.entries(votes)) {
    if (n > bestN) { bestN = n; best = vk.split(',').map(Number) }
  }
  return best
}

/**
 * BFS layout for zones: assigns grid coordinates to each zone.
 * startZoneID: the zone to place at the origin.
 * Returns { [zoneID]: { gx, gy } }
 */
export function layoutZones(adj, dirVotes, startZoneID) {
  const ADJ8 = [[1,0],[-1,0],[0,1],[0,-1],[1,-1],[-1,-1],[1,1],[-1,1]]
  const layout = {}, occupied = new Set()
  const key = (x, y) => `${x},${y}`

  function freeCell(gx, gy, pgx, pgy) {
    if (!occupied.has(key(gx, gy))) return [gx, gy]
    if (pgx !== null) {
      for (const [dx, dy] of ADJ8) {
        const px = pgx + dx, py = pgy + dy
        if (!occupied.has(key(px, py))) return [px, py]
      }
    }
    for (let r = 1; r <= 10; r++) {
      for (let dx = -r; dx <= r; dx++) {
        for (let dy = -r; dy <= r; dy++) {
          if (Math.abs(dx) !== r && Math.abs(dy) !== r) continue
          if (!occupied.has(key(gx + dx, gy + dy))) return [gx + dx, gy + dy]
        }
      }
    }
    return [gx, gy]
  }

  const zids = Object.keys(adj).map(Number)
  if (!zids.length) return {}

  const start = zids.includes(startZoneID) ? startZoneID : zids[0]
  const queue = [{ id: start, gx: 0, gy: 0, pgx: null, pgy: null }]
  const seen  = new Set()

  while (queue.length) {
    const { id, gx, gy, pgx, pgy } = queue.shift()
    if (seen.has(id)) continue
    seen.add(id)
    const [fx, fy] = freeCell(gx, gy, pgx, pgy)
    layout[id] = { gx: fx, gy: fy }
    occupied.add(key(fx, fy))
    const neighbors = [...adj[id]].filter(n => !seen.has(n))
    neighbors.forEach((nid, i) => {
      let dir = dominantDir(dirVotes, id, nid)
      if (!dir) {
        // Invert the reverse-direction vote if the forward vote is missing.
        const rev = dominantDir(dirVotes, nid, id)
        if (rev) dir = [-rev[0], -rev[1]]
      }
      if (!dir) dir = ADJ8[i % ADJ8.length]
      queue.push({ id: nid, gx: fx + dir[0], gy: fy + dir[1], pgx: fx, pgy: fy })
    })
  }

  // Isolated zones not reachable from start.
  let ix = 0
  for (const zid of zids) {
    if (layout[zid]) continue
    while (occupied.has(key(ix, 3))) ix++
    layout[zid] = { gx: ix++, gy: 3 }
  }

  return layout
}

/**
 * BFS room layout within a single zone.
 * rooms: already filtered to only this zone's rooms, with cross-zone exits removed.
 * Returns { [roomID]: { gx, gy } }
 *
 * Uses both forward exits and reverse edges so that rooms only reachable via
 * an unwalked passage (exit destination = 0, but another room points here) are
 * still placed in the correct grid position relative to their neighbors.
 * Any rooms that remain disconnected from the start are appended below.
 */
export function layoutRooms(rooms, startID) {
  const revEdges = buildReverseEdgeMap(rooms)
  const layout = {}, occupied = new Set()
  const key = (x, y) => `${x},${y}`
  const queue = [{ id: startID, gx: 0, gy: 0 }]
  const seen  = new Set()
  while (queue.length) {
    const { id, gx, gy } = queue.shift()
    if (seen.has(id)) continue
    seen.add(id)
    let fx = gx, fy = gy, nudge = 0
    while (occupied.has(key(fx, fy))) { fx++; nudge++; if (nudge > 20) break }
    layout[id] = { gx: fx, gy: fy }
    occupied.add(key(fx, fy))
    const room = rooms[id]
    if (!room) continue
    // Forward exits — deduplicate by destination before pushing.
    const exitsByDest = {}
    for (const [dir, destID] of Object.entries(room.exits)) {
      if (!destID || seen.has(destID)) continue
      if (!exitsByDest[destID]) exitsByDest[destID] = []
      exitsByDest[destID].push(dir)
    }
    for (const [destIDStr, dirs] of Object.entries(exitsByDest)) {
      const destID = parseInt(destIDStr)
      if (seen.has(destID)) continue
      const bestDir = pickBestDir(dirs, rooms, destID, id)
      const vec = DIR_VEC[bestDir.replace(/-\w+$/, '')]
      if (!vec) continue
      queue.push({ id: destID, gx: fx + vec[0], gy: fy + vec[1] })
    }
    // Reverse edges
    for (const { fromID, revDir } of (revEdges[id] || [])) {
      if (seen.has(fromID)) continue
      const vec = DIR_VEC[revDir]
      if (!vec) continue
      queue.push({ id: fromID, gx: fx + vec[0], gy: fy + vec[1] })
    }
  }

  // Disconnected components: place below the main layout in rows
  const unplaced = Object.keys(rooms).map(Number).filter(id => !layout[id])
  if (unplaced.length) {
    const maxGy = Object.values(layout).reduce((m, p) => Math.max(m, p.gy), -1)
    let col = 0, row = maxGy + 2
    for (const id of unplaced) {
      while (occupied.has(key(col, row))) col++
      layout[id] = { gx: col, gy: row }
      occupied.add(key(col, row))
      col++
    }
  }

  return layout
}
