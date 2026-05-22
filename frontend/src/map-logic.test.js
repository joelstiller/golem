import { describe, it, expect } from 'vitest'
import {
  parseFastwalk,
  bfsPath,
  buildZoneGraph,
  buildReverseEdgeMap,
  dominantDir,
  layoutZones,
  layoutRooms,
  OPPOSITE,
} from './map-logic.js'

// ── parseFastwalk ─────────────────────────────────────────────────────────────

describe('parseFastwalk', () => {
  it('expands repeated directions', () => {
    expect(parseFastwalk('3n')).toEqual(['n', 'n', 'n'])
    expect(parseFastwalk('2s4e')).toEqual(['s', 's', 'e', 'e', 'e', 'e'])
  })

  it('returns null for intercardinal directions (not supported)', () => {
    expect(parseFastwalk('2ne1sw')).toBeNull()
    expect(parseFastwalk('3se')).toBeNull()
  })

  it('handles mixed with and without counts', () => {
    expect(parseFastwalk('3nen')).toEqual(['n', 'n', 'n', 'e', 'n'])
  })

  it('returns null for strings without digits', () => {
    // plain MUD words must not be parsed as fastwalk
    expect(parseFastwalk('north')).toBeNull()
    expect(parseFastwalk('end')).toBeNull()
    expect(parseFastwalk('news')).toBeNull()
  })

  it('returns null for invalid direction sequences', () => {
    expect(parseFastwalk('xyz3')).toBeNull()
    expect(parseFastwalk('n3xyz')).toBeNull()
  })

  it('returns null for empty input', () => {
    expect(parseFastwalk('')).toBeNull()
    expect(parseFastwalk('   ')).toBeNull()
  })

  it('is case-insensitive', () => {
    expect(parseFastwalk('3N2E')).toEqual(['n', 'n', 'n', 'e', 'e'])
  })

  it('handles up and down', () => {
    expect(parseFastwalk('2u1d')).toEqual(['u', 'u', 'd'])
  })
})

// ── OPPOSITE table ────────────────────────────────────────────────────────────

describe('OPPOSITE', () => {
  const pairs = [
    ['north', 'south'],
    ['east', 'west'],
    ['up', 'down'],
  ]
  for (const [a, b] of pairs) {
    it(`${a} ↔ ${b}`, () => {
      expect(OPPOSITE[a]).toBe(b)
      expect(OPPOSITE[b]).toBe(a)
    })
  }
})

// ── bfsPath ───────────────────────────────────────────────────────────────────

describe('bfsPath', () => {
  // Simple linear chain: 1→2→3→4
  const chain = {
    1: { id: 1, zone_id: 1, exits: { east: 2 } },
    2: { id: 2, zone_id: 1, exits: { east: 3, west: 1 } },
    3: { id: 3, zone_id: 1, exits: { east: 4, west: 2 } },
    4: { id: 4, zone_id: 1, exits: { west: 3 } },
  }

  it('finds a direct path', () => {
    expect(bfsPath(chain, 1, 4)).toEqual(['east', 'east', 'east'])
  })

  it('finds reverse path', () => {
    expect(bfsPath(chain, 4, 1)).toEqual(['west', 'west', 'west'])
  })

  it('returns [] when already there', () => {
    expect(bfsPath(chain, 2, 2)).toEqual([])
  })

  it('returns null when destination unreachable', () => {
    const isolated = { ...chain, 99: { id: 99, zone_id: 1, exits: {} } }
    expect(bfsPath(isolated, 1, 99)).toBeNull()
  })

  it('finds shortest path in a branching graph', () => {
    // 1 → 2 → 4  (2 hops)
    // 1 → 3 → 4  (also 2 hops, different route)
    const rooms = {
      1: { id: 1, zone_id: 1, exits: { north: 2, east: 3 } },
      2: { id: 2, zone_id: 1, exits: { south: 1, east: 4 } },
      3: { id: 3, zone_id: 1, exits: { west: 1, north: 4 } },
      4: { id: 4, zone_id: 1, exits: { west: 2, south: 3 } },
    }
    const path = bfsPath(rooms, 1, 4)
    expect(path).toHaveLength(2)
  })

  it('prefers the reverse-consistent direction when exits duplicate a destination', () => {
    // Room 10 has both east→20 and south→20 (mapper artifact).
    // Room 20 has north→10, so the expected direction 10→20 is south.
    const rooms = {
      10: { id: 10, zone_id: 1, exits: { east: 20, south: 20 } },
      20: { id: 20, zone_id: 1, exits: { north: 10 } },
    }
    const path = bfsPath(rooms, 10, 20)
    expect(path).toEqual(['south'])
  })

  it('falls back to first exit when reverse exit is absent', () => {
    const rooms = {
      10: { id: 10, zone_id: 1, exits: { east: 20, south: 20 } },
      20: { id: 20, zone_id: 1, exits: {} },
    }
    const path = bfsPath(rooms, 10, 20)
    expect(path).toHaveLength(1)
    expect(['east', 'south']).toContain(path[0])
  })

  it('mirrors the dcastle zone 29→30 bug scenario', () => {
    // Room 3071 (zone 29) has east:3102 and south:3102.
    // Room 3102 (zone 30) has north:3071 — so south should be chosen.
    const rooms = {
      3071: { id: 3071, zone_id: 29, exits: { east: 3102, north: 3030, south: 3102 } },
      3030: { id: 3030, zone_id: 29, exits: { north: 3025, south: 3071 } },
      3025: { id: 3025, zone_id: 29, exits: { south: 3030 } },
      3102: { id: 3102, zone_id: 30, exits: { north: 3071, south: 3105 } },
      3105: { id: 3105, zone_id: 30, exits: { north: 3102 } },
    }
    const path = bfsPath(rooms, 3071, 3102)
    expect(path).toEqual(['south'])
  })
})

// ── buildReverseEdgeMap ───────────────────────────────────────────────────────

describe('buildReverseEdgeMap', () => {
  it('maps dest → [{fromID, revDir}]', () => {
    const rooms = {
      1: { id: 1, zone_id: 1, exits: { east: 2 } },
      2: { id: 2, zone_id: 1, exits: { west: 1 } },
    }
    const rev = buildReverseEdgeMap(rooms)
    // Room 1 has east→2, so rev[2] should contain {fromID:1, revDir:'west'}
    expect(rev[2]).toContainEqual({ fromID: 1, revDir: 'west' })
    // Room 2 has west→1, so rev[1] should contain {fromID:2, revDir:'east'}
    expect(rev[1]).toContainEqual({ fromID: 2, revDir: 'east' })
  })

  it('skips exits with destination 0', () => {
    const rooms = { 1: { id: 1, zone_id: 1, exits: { east: 0 } } }
    const rev = buildReverseEdgeMap(rooms)
    expect(Object.keys(rev)).toHaveLength(0)
  })
})

// ── bfsPath confirmed-only traversal ─────────────────────────────────────────

describe('bfsPath confirmed-exit-only traversal', () => {
  it('does not traverse unresolved exits (dest = 0)', () => {
    // Room 10 has west:0 (exit exists but destination unknown).
    // Room 20 has east:10. Without a confirmed forward exit from 10 to 20,
    // BFS must not attempt the journey — sending "west" could go anywhere.
    const rooms = {
      10: { id: 10, zone_id: 1, exits: { west: 0 } },
      20: { id: 20, zone_id: 1, exits: { east: 10 } },
    }
    expect(bfsPath(rooms, 10, 20)).toBeNull()
  })

  it('finds path when both directions are confirmed', () => {
    // Once room 10 west is confirmed as 20, BFS finds the path.
    const rooms = {
      10: { id: 10, zone_id: 1, exits: { west: 20 } },
      20: { id: 20, zone_id: 1, exits: { east: 10 } },
    }
    expect(bfsPath(rooms, 10, 20)).toEqual(['west'])
    expect(bfsPath(rooms, 20, 10)).toEqual(['east'])
  })

  it('returns null when destination only reachable via unconfirmed exits', () => {
    // Chain where only some exits are confirmed — gap prevents routing.
    const rooms = {
      1: { id: 1, zone_id: 1, exits: { east: 2 } },
      2: { id: 2, zone_id: 1, exits: { east: 0 } },  // unresolved — blocks forward BFS
      3: { id: 3, zone_id: 1, exits: { west: 2 } },
    }
    expect(bfsPath(rooms, 1, 3)).toBeNull()
  })
})

// ── buildZoneGraph ────────────────────────────────────────────────────────────

describe('buildZoneGraph', () => {
  const rooms = {
    1: { id: 1, zone_id: 10, exits: { south: 2 } },
    2: { id: 2, zone_id: 20, exits: { north: 1 } },
  }

  it('detects cross-zone connections', () => {
    const { adj } = buildZoneGraph(rooms)
    expect([...adj[10]]).toContain(20)
    expect([...adj[20]]).toContain(10)
  })

  it('counts rooms per zone', () => {
    const { counts } = buildZoneGraph(rooms)
    expect(counts[10]).toBe(1)
    expect(counts[20]).toBe(1)
  })

  it('votes the correct direction between zones', () => {
    const { dirVotes } = buildZoneGraph(rooms)
    const d = dominantDir(dirVotes, 10, 20)
    // zone 10 → zone 20 via south exit → vector [0,1]
    expect(d).toEqual([0, 1])
  })

  it('deduplicates duplicate exits to same zone', () => {
    // Zone 29 room has both east and south leading to zone 30.
    // Room in zone 30 has north back → south should win.
    const dupRooms = {
      3071: { id: 3071, zone_id: 29, exits: { east: 3102, south: 3102, north: 3030 } },
      3030: { id: 3030, zone_id: 29, exits: { south: 3071 } },
      3102: { id: 3102, zone_id: 30, exits: { north: 3071 } },
    }
    const { dirVotes } = buildZoneGraph(dupRooms)
    // Vote for 29→30 should be south [0,1], not east [1,0]
    const d = dominantDir(dirVotes, 29, 30)
    expect(d).toEqual([0, 1])
  })

  it('records inverse direction vote so layout works from either zone as origin', () => {
    // Zone 3 has a room exiting east into zone 54. Zone 54 has no recorded exit back.
    // buildZoneGraph must still record a vote for 54→3 = west so the layout
    // is correct whether we start the BFS from zone 3 OR from zone 54.
    const rooms = {
      382: { id: 382, zone_id: 3,  exits: { east: 6495 } },
      6495: { id: 6495, zone_id: 54, exits: { west: 0 } },  // unwalked west
    }
    const { dirVotes } = buildZoneGraph(rooms)
    // Forward: 3→54 should be east [1,0]
    expect(dominantDir(dirVotes, 3, 54)).toEqual([1, 0])
    // Inverse: 54→3 must be west [-1,0], even though no zone-54 room has a
    // recorded exit back to zone 3.
    expect(dominantDir(dirVotes, 54, 3)).toEqual([-1, 0])
  })

  it('accumulates votes from multiple rooms', () => {
    // Two rooms in zone 1 exit south into zone 2; two rooms in zone 2 exit north back.
    // Each room pair contributes: 1 forward vote + 1 inverse vote from the other side.
    // So 2 forward + 2 inverse = 4 total votes for 1→2 south.
    const multiRooms = {
      1: { id: 1, zone_id: 1, exits: { south: 3 } },
      2: { id: 2, zone_id: 1, exits: { south: 4 } },
      3: { id: 3, zone_id: 2, exits: { north: 1 } },
      4: { id: 4, zone_id: 2, exits: { north: 2 } },
    }
    const { dirVotes } = buildZoneGraph(multiRooms)
    // South [0,1] should dominate for 1→2
    expect(dominantDir(dirVotes, 1, 2)).toEqual([0, 1])
    // North [0,-1] should dominate for 2→1
    expect(dominantDir(dirVotes, 2, 1)).toEqual([0, -1])
  })
})

// ── layoutZones ───────────────────────────────────────────────────────────────

describe('layoutZones', () => {
  it('places start zone at origin', () => {
    const adj   = { 1: new Set([2]), 2: new Set([1]) }
    const votes = { '1,2': { '0,1': 1 }, '2,1': { '0,-1': 1 } }
    const layout = layoutZones(adj, votes, 1)
    expect(layout[1]).toEqual({ gx: 0, gy: 0 })
  })

  it('places connected zone in the voted direction', () => {
    const adj   = { 1: new Set([2]), 2: new Set([1]) }
    const votes = { '1,2': { '0,1': 2 }, '2,1': { '0,-1': 2 } }
    const layout = layoutZones(adj, votes, 1)
    // Zone 2 should be south of zone 1 → gy should be > 0
    expect(layout[2].gy).toBeGreaterThan(layout[1].gy)
    expect(layout[2].gx).toBe(layout[1].gx)
  })

  it('does not assign the same grid cell to two zones', () => {
    const adj = {
      1: new Set([2, 3]),
      2: new Set([1]),
      3: new Set([1]),
    }
    // Both 2 and 3 want to go south of 1 — collision resolution must give them distinct cells.
    const votes = {
      '1,2': { '0,1': 1 },
      '1,3': { '0,1': 1 },
      '2,1': { '0,-1': 1 },
      '3,1': { '0,-1': 1 },
    }
    const layout = layoutZones(adj, votes, 1)
    const positions = Object.values(layout).map(p => `${p.gx},${p.gy}`)
    const unique = new Set(positions)
    expect(unique.size).toBe(positions.length)
  })

  it('returns empty object for empty graph', () => {
    expect(layoutZones({}, {}, 1)).toEqual({})
  })

  it('places zones consistently regardless of which zone is the BFS origin', () => {
    // Zone A exits east to zone B. Zone B has no recorded exit back (unwalked).
    // From A: B should be east (right). From B: A should be west (left).
    // The relative positions must be the same whichever zone we start from.
    const adj   = { 1: new Set([2]), 2: new Set([1]) }
    // Only the A→B direction is voted; buildZoneGraph's inverse vote supplies B→A.
    const votes = { '1,2': { '1,0': 1 }, '2,1': { '-1,0': 1 } }

    const fromA = layoutZones(adj, votes, 1)
    const fromB = layoutZones(adj, votes, 2)

    // From A as origin (0,0): B should be to the right (gx > 0)
    expect(fromA[2].gx).toBeGreaterThan(fromA[1].gx)
    // From B as origin (0,0): A should be to the left (gx < 0)
    expect(fromB[1].gx).toBeLessThan(fromB[2].gx)
    // The relative difference in gx should be the same magnitude
    expect(fromA[2].gx - fromA[1].gx).toBe(fromB[2].gx - fromB[1].gx)
  })
})

// ── layoutRooms ───────────────────────────────────────────────────────────────

describe('layoutRooms', () => {
  const rooms = {
    1: { id: 1, zone_id: 1, exits: { east: 2, south: 3 } },
    2: { id: 2, zone_id: 1, exits: { west: 1 } },
    3: { id: 3, zone_id: 1, exits: { north: 1 } },
  }

  it('places start room at origin', () => {
    const layout = layoutRooms(rooms, 1)
    expect(layout[1]).toEqual({ gx: 0, gy: 0 })
  })

  it('places rooms in their exit direction', () => {
    const layout = layoutRooms(rooms, 1)
    // east → [1,0]
    expect(layout[2]).toEqual({ gx: 1, gy: 0 })
    // south → [0,1]
    expect(layout[3]).toEqual({ gx: 0, gy: 1 })
  })

  it('does not assign the same grid cell to two rooms', () => {
    // Three rooms all want to be south of room 1 — only one can be at (0,1).
    const crowded = {
      1: { id: 1, zone_id: 1, exits: { south: 2 } },
      2: { id: 2, zone_id: 1, exits: { north: 1, south: 3 } },
      3: { id: 3, zone_id: 1, exits: { north: 2 } },
    }
    const layout = layoutRooms(crowded, 1)
    const positions = Object.values(layout).map(p => `${p.gx},${p.gy}`)
    expect(new Set(positions).size).toBe(positions.length)
  })

  it('handles a single room', () => {
    const layout = layoutRooms({ 5: { id: 5, zone_id: 1, exits: {} } }, 5)
    expect(layout[5]).toEqual({ gx: 0, gy: 0 })
  })

  it('includes rooms reachable only via reverse edge', () => {
    // Room 10 has west:0 (unwalked). Room 20 has east:10.
    // Starting from 10, room 20 should still appear in layout.
    const rooms = {
      10: { id: 10, zone_id: 1, exits: { west: 0 } },
      20: { id: 20, zone_id: 1, exits: { east: 10 } },
    }
    const layout = layoutRooms(rooms, 10)
    expect(layout[20]).toBeDefined()
    // Room 20 is to the west of room 10 (revDir of east is west → vec [-1,0])
    expect(layout[20].gx).toBeLessThan(layout[10].gx)
  })

  it('places disconnected rooms below the main cluster', () => {
    // Rooms 1 and 2 are connected; room 99 is isolated with no edges to either.
    const rooms = {
      1: { id: 1, zone_id: 1, exits: { east: 2 } },
      2: { id: 2, zone_id: 1, exits: { west: 1 } },
      99: { id: 99, zone_id: 1, exits: {} },
    }
    const layout = layoutRooms(rooms, 1)
    expect(layout[99]).toBeDefined()
    expect(layout[99].gy).toBeGreaterThan(layout[1].gy)
    expect(layout[99].gy).toBeGreaterThan(layout[2].gy)
  })
})
