import snapshot from '../../docs/api/control-center-cc01.json'
import type { ControlCenterFixture } from '../tests/control-center-fixture'

// The browser bundles only the synthetic snapshot. Playwright reads it from disk.
export function loadControlCenterCC01(): ControlCenterFixture {
  return snapshot as ControlCenterFixture
}
