import { adoptLegacyStorage } from './legacy'

try { adoptLegacyStorage(localStorage) } catch { /* Storage is unavailable. */ }
