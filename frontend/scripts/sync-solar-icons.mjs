#!/usr/bin/env node
// Extracts ONLY the Solar SVG icon bodies used in Edzet from @iconify-json/solar
// into offline generated modules (solarData.ts + solarExports.ts).
//
// Usage:
//   node scripts/sync-solar-icons.mjs          # regenerate files
//   node scripts/sync-solar-icons.mjs --check  # verify files are up-to-date and 100% mapped
import { existsSync, mkdirSync, readdirSync, readFileSync, writeFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const require = createRequire(import.meta.url)
const FRONTEND_ROOT = fileURLToPath(new URL('../', import.meta.url))
const OUT_DIR = resolve(FRONTEND_ROOT, 'src/lib/ui/icons')
const DATA_PATH = join(OUT_DIR, 'solarData.ts')
const EXPORTS_PATH = join(OUT_DIR, 'solarExports.ts')
const CHECK_ONLY = process.argv.includes('--check')

const VARIANTS = ['bold-duotone', 'line-duotone', 'linear', 'bold']
const FALLBACK_ORDER = {
  'bold-duotone': ['bold-duotone', 'bold', 'line-duotone', 'linear', 'outline', 'broken'],
  'line-duotone': ['line-duotone', 'linear', 'outline', 'bold-duotone', 'bold', 'broken'],
  linear: ['linear', 'outline', 'line-duotone', 'broken', 'bold-duotone', 'bold'],
  bold: ['bold', 'bold-duotone', 'linear', 'line-duotone', 'outline', 'broken'],
}

// Semantic mapping from every Lucide symbol imported in Edzet to a Solar base icon
// (or a Solar-styled custom geometric glyph below when Solar lacks an exact glyph).
const LUCIDE_TO_SOLAR = {
  Activity: 'pulse',
  AlertTriangle: 'danger-triangle',
  AlignCenterHorizontal: 'align-horizontal-center',
  AlignCenterVertical: 'align-vertical-center',
  AlignEndHorizontal: 'align-right',
  AlignEndVertical: 'align-bottom',
  AlignHorizontalDistributeCenter: 'align-horizontal-spacing',
  AlignLeft: 'text-align-left',
  AlignRight: 'text-align-right',
  AlignStartHorizontal: 'align-left',
  AlignStartVertical: 'align-top',
  AlignVerticalDistributeCenter: 'align-vertical-spacing',
  AppWindow: 'window-frame',
  Archive: 'archive',
  ArchiveRestore: 'archive-up',
  ArrowDown: 'arrow-down',
  ArrowDownToLine: 'arrow-down-to-line',
  ArrowDownWideNarrow: 'sort-from-top-to-bottom',
  ArrowLeft: 'arrow-left',
  ArrowLeftRight: 'transfer-horizontal',
  ArrowLeftToLine: 'arrow-left-to-line',
  ArrowRight: 'arrow-right',
  ArrowRightToLine: 'arrow-right-to-line',
  ArrowUp: 'arrow-up',
  ArrowUpCircle: 'round-arrow-up',
  ArrowUpDown: 'transfer-vertical',
  ArrowUpNarrowWide: 'sort-from-bottom-to-top',
  ArrowUpRight: 'arrow-right-up',
  ArrowUpToLine: 'arrow-up-to-line',
  Asterisk: 'asterisk',
  AtSign: 'mention-circle',
  AudioLines: 'soundwave',
  Ban: 'forbidden-circle',
  Baseline: 'text-format',
  Bell: 'bell',
  Blocks: 'blocks',
  Bold: 'text-bold',
  Book: 'book',
  BookMarked: 'book-bookmark',
  BookOpen: 'book-2',
  Bookmark: 'bookmark',
  BookmarkCheck: 'bookmark-check',
  BookmarkPlus: 'bookmark-plus',
  Bot: 'bot',
  Braces: 'braces',
  Brain: 'brain',
  Brush: 'paint-brush',
  Calculator: 'calculator',
  Calendar: 'calendar',
  CalendarClock: 'calendar-date',
  Camera: 'camera',
  ChartColumn: 'chart-2',
  ChartLine: 'graph-up',
  ChartPie: 'pie-chart-2',
  Check: 'check',
  CheckCheck: 'check-read',
  CheckCircle: 'check-circle',
  CheckCircle2: 'check-circle',
  CheckSquare: 'check-square',
  ChevronDown: 'alt-arrow-down',
  ChevronLeft: 'alt-arrow-left',
  ChevronRight: 'alt-arrow-right',
  ChevronUp: 'alt-arrow-up',
  ChevronsDownUp: 'chevrons-down-up',
  ChevronsLeft: 'double-alt-arrow-left',
  ChevronsRight: 'double-alt-arrow-right',
  ChevronsUpDown: 'chevrons-up-down',
  Circle: 'circle',
  CircleAlert: 'danger-circle',
  CircleArrowUp: 'round-arrow-up',
  CircleCheck: 'check-circle',
  CircleDot: 'circle-dot',
  CircleHelp: 'question-circle',
  CircleX: 'close-circle',
  Clipboard: 'clipboard',
  ClipboardCheck: 'clipboard-check',
  ClipboardPaste: 'clipboard-paste',
  Clock: 'clock-circle',
  Clock3: 'clock-circle',
  Cloud: 'cloud',
  Code: 'code',
  Code2: 'code-2',
  CodeXml: 'code',
  Coins: 'coins',
  Columns2: 'columns-2',
  Columns3: 'columns-3',
  Command: 'command',
  Compass: 'compass',
  Component: 'widget-4',
  Copy: 'copy',
  Crop: 'crop',
  Crosshair: 'gps',
  Database: 'database',
  Diamond: 'diamond',
  Download: 'download-minimalistic',
  Ellipsis: 'menu-dots',
  Eraser: 'eraser',
  ExternalLink: 'export',
  Eye: 'eye',
  EyeOff: 'eye-closed',
  Feather: 'feather',
  File: 'file',
  FileArchive: 'file-zip',
  FileCode: 'file-code',
  FileCode2: 'file-code',
  FileCog: 'file-cog',
  FileDown: 'file-download',
  FileImage: 'file-image',
  FileMusic: 'file-audio',
  FileOutput: 'file-right',
  FilePen: 'file-pen',
  FilePenLine: 'file-pen',
  FilePlus: 'file-plus',
  FilePlus2: 'file-plus',
  FileQuestion: 'file-question-mark',
  FileSignature: 'file-pen',
  FileSpreadsheet: 'file-spreadsheet',
  FileText: 'document-text',
  FileType: 'file-type',
  FileUp: 'file-send',
  Files: 'documents',
  Film: 'clapperboard-play',
  Filter: 'filter',
  Flag: 'flag',
  FlaskConical: 'flask',
  Focus: 'object-scan',
  Folder: 'folder',
  FolderGit2: 'folder-git',
  FolderInput: 'move-to-folder',
  FolderKanban: 'folder-kanban',
  FolderMinus: 'folder-minus',
  FolderOpen: 'folder-open',
  FolderPlus: 'folder-plus',
  FolderTree: 'folder-tree',
  Frame: 'frame',
  Funnel: 'filter',
  Gauge: 'speedometer-middle',
  GitBranch: 'git-branch',
  GitCompareArrows: 'git-diff',
  Globe: 'global',
  GraduationCap: 'square-academic-cap',
  Grid2x2: 'grid-2x2',
  Grid3x3: 'grid-3x3',
  Grip: 'grip',
  GripVertical: 'grip-vertical',
  Group: 'union',
  Hand: 'hand',
  HardDrive: 'ssd-square',
  Hash: 'hashtag',
  Heading: 'text-heading',
  Heading1: 'custom-heading-1',
  Heading2: 'custom-heading-2',
  Heading3: 'custom-heading-3',
  Headphones: 'headphones-round',
  Heart: 'heart',
  Highlighter: 'highlighter',
  History: 'history',
  House: 'home-2',
  Image: 'gallery',
  ImageOff: 'gallery-off',
  ImagePlus: 'gallery-plus',
  IndentDecrease: 'list-indent-decrease',
  IndentIncrease: 'list-indent-increase',
  Info: 'info-circle',
  Italic: 'text-italic',
  Key: 'key',
  Keyboard: 'keyboard',
  Languages: 'translation',
  Layers: 'layers',
  LayoutDashboard: 'widget-2',
  LayoutGrid: 'widget-5',
  LayoutList: 'layout-list',
  LayoutTemplate: 'panels-top-left',
  Library: 'library',
  Lightbulb: 'lightbulb',
  Link: 'link-minimalistic-2',
  Link2: 'link-minimalistic-2',
  Link2Off: 'unlink-minimalistic',
  List: 'list',
  ListChecks: 'checklist',
  ListEnd: 'list-down',
  ListIndentDecrease: 'list-indent-decrease',
  ListIndentIncrease: 'list-indent-increase',
  ListOrdered: 'list-ordered',
  ListPlus: 'list-plus',
  ListTree: 'list-arrow-down-minimalistic',
  Loader: 'loader',
  LoaderCircle: 'loader',
  LocateFixed: 'gps',
  Lock: 'lock',
  LockKeyhole: 'lock-keyhole',
  LockOpen: 'lock-unlocked',
  Mail: 'letter',
  Map: 'map',
  MapPin: 'map-point',
  Maximize2: 'maximize',
  Menu: 'hamburger-menu',
  MessageCircle: 'chat-round-dots',
  MessageSquare: 'chat-square',
  MessageSquarePlus: 'chat-square-plus',
  MessageSquareQuote: 'chat-square-quote',
  MessageSquareText: 'chat-square-2',
  MessageSquareWarning: 'chat-square-warning',
  Mic: 'microphone-2',
  MicOff: 'microphone-2-off',
  Minimize2: 'minimize',
  Minus: 'minus',
  Monitor: 'monitor',
  MonitorPlay: 'screencast-2',
  MonitorSmartphone: 'monitor-smartphone',
  Moon: 'moon',
  MousePointer2: 'cursor',
  Music: 'music-note',
  Newspaper: 'feed',
  NotebookPen: 'notebook',
  Package: 'box',
  PaintBucket: 'paint-bucket',
  Paintbrush: 'paint-brush',
  Palette: 'palette',
  PanelBottom: 'panel-bottom',
  PanelLeft: 'panel-left',
  PanelLeftClose: 'panel-left-close',
  PanelLeftOpen: 'panel-left-open',
  PanelRight: 'panel-right',
  PanelRightClose: 'panel-right-close',
  PanelRightOpen: 'panel-right-open',
  PanelTop: 'panel-top',
  Paperclip: 'paperclip',
  Pause: 'pause',
  PenLine: 'pen-2',
  PenTool: 'pen-tool',
  Pencil: 'pen-2',
  PencilLine: 'pen-2',
  PictureInPicture2: 'pip',
  Pin: 'pin',
  PinOff: 'pin-off',
  Pipette: 'pipette',
  Play: 'play',
  Plug: 'plug',
  Plus: 'add',
  Presentation: 'presentation-graph',
  Printer: 'printer',
  Puzzle: 'puzzle',
  QrCode: 'qr-code',
  Quote: 'quote',
  Ratio: 'scale',
  RectangleHorizontal: 'rectangle',
  Redo2: 'undo-right-round',
  RefreshCw: 'refresh',
  Repeat: 'repeat',
  Rocket: 'rocket-2',
  RotateCcw: 'rotate-anticlockwise',
  RotateCw: 'rotate-clockwise',
  Rows2: 'rows-2',
  Rows3: 'rows-3',
  Save: 'diskette',
  Scaling: 'scaling',
  Scan: 'scanner',
  ScanLine: 'scanner-2',
  Scissors: 'scissors',
  ScreenShare: 'screen-share',
  Search: 'magnifer',
  Send: 'plain',
  SendHorizontal: 'plain',
  SeparatorHorizontal: 'separator-horizontal',
  Server: 'server',
  Settings: 'settings',
  Shapes: 'widget-4',
  Share2: 'share',
  Sheet: 'sheet',
  Shield: 'shield',
  ShieldAlert: 'shield-warning',
  ShieldCheck: 'shield-check',
  ShieldOff: 'shield-off',
  Sigma: 'custom-sigma',
  SlidersHorizontal: 'tuning-2',
  Smartphone: 'smartphone',
  SmartphoneNfc: 'smartphone-vibration',
  Snowflake: 'snowflake',
  Sparkles: 'sparkles',
  SpellCheck: 'text-field-focus',
  Square: 'stop',
  SquareCheck: 'check-square',
  SquarePlus: 'add-square',
  SquareSplitHorizontal: 'table-columns-split',
  Star: 'star',
  StickyNote: 'sticker-square',
  Strikethrough: 'text-cross',
  Subscript: 'subscript',
  Sun: 'sun-2',
  Superscript: 'superscript',
  Table: 'table',
  Table2: 'table-minimalistic',
  TableOfContents: 'list-arrow-down-minimalistic',
  TableProperties: 'table-properties',
  Tablet: 'tablet',
  Tag: 'tag',
  Tags: 'tag-horizontal',
  Target: 'target',
  Terminal: 'programming',
  TextAlignCenter: 'text-align-center',
  TextAlignEnd: 'text-align-right',
  TextAlignJustify: 'custom-text-align-justify',
  TextAlignStart: 'text-align-left',
  TextCursorInput: 'text-field',
  TextSelect: 'selection',
  Timer: 'stopwatch',
  Trash: 'trash-bin-trash',
  Trash2: 'trash-bin-trash',
  Triangle: 'custom-triangle',
  TriangleAlert: 'danger-triangle',
  TriangleExclamationPoint: 'danger-triangle',
  Type: 'text',
  Underline: 'text-underline',
  Undo2: 'undo-left-round',
  Ungroup: 'exclude',
  Upload: 'upload-minimalistic',
  User: 'user',
  Users: 'users-group-rounded',
  VectorSquare: 'layout-freeform',
  Video: 'videocamera',
  Volume2: 'volume-loud',
  VolumeX: 'volume-cross',
  Wand: 'magic-stick-3',
  Wand2: 'magic-stick-3',
  WandSparkles: 'magic-stick-3',
  Wifi: 'wi-fi',
  WifiOff: 'wi-fi-off',
  Workflow: 'workflow',
  WrapText: 'paragraph',
  Wrench: 'wrench',
  X: 'close',
  Zap: 'bolt',
  ZoomIn: 'magnifer-zoom-in',
  ZoomOut: 'magnifer-zoom-out',
}

// Solar-styled 24x24 geometric glyphs for the 6 symbols not in Solar's base catalog.
// Every glyph ships all 4 variants using Solar's exact visual grammar (1.5px rounded
// strokes for linear/line-duotone, filled rounded geometry + opacity=".5" for bold-duotone).
const CUSTOM_SOLAR_GLYPHS = {
  'custom-triangle': {
    'bold-duotone':
      '<path fill="currentColor" d="M10.17 4.25c.8-1.39 2.86-1.39 3.66 0l7.52 13.02c.8 1.39-.2 3.13-1.83 3.13H4.48c-1.63 0-2.63-1.74-1.83-3.13z" opacity=".5"/><path fill="currentColor" d="M12 3.2c.68 0 1.36.35 1.83 1.05l7.52 13.02c.8 1.39-.2 3.13-1.83 3.13H12z"/>',
    'line-duotone':
      '<path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5" d="M10.29 4.86L2.82 17.8a1.8 1.8 0 0 0 1.56 2.7h15.24a1.8 1.8 0 0 0 1.56-2.7L13.71 4.86a1.98 1.98 0 0 0-3.42 0Z"/><path fill="none" stroke="currentColor" stroke-linecap="round" stroke-width="1.5" d="M12 9.5v6.5" opacity=".4"/>',
    linear:
      '<path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5" d="M10.29 4.86L2.82 17.8a1.8 1.8 0 0 0 1.56 2.7h15.24a1.8 1.8 0 0 0 1.56-2.7L13.71 4.86a1.98 1.98 0 0 0-3.42 0Z"/>',
    bold:
      '<path fill="currentColor" d="M10.17 4.25c.8-1.39 2.86-1.39 3.66 0l7.52 13.02c.8 1.39-.2 3.13-1.83 3.13H4.48c-1.63 0-2.63-1.74-1.83-3.13z"/>',
  },
  'custom-text-align-justify': {
    'bold-duotone':
      '<path fill="currentColor" d="M3 5.25h18a.75.75 0 0 1 0 1.5H3a.75.75 0 0 1 0-1.5m0 8h18a.75.75 0 0 1 0 1.5H3a.75.75 0 0 1 0-1.5"/><path fill="currentColor" d="M3 9.25h18a.75.75 0 0 1 0 1.5H3a.75.75 0 0 1 0-1.5m0 8h18a.75.75 0 0 1 0 1.5H3a.75.75 0 0 1 0-1.5" opacity=".5"/>',
    'line-duotone':
      '<path fill="none" stroke="currentColor" stroke-linecap="round" stroke-width="1.5" d="M3 6h18M3 14h18"/><path fill="none" stroke="currentColor" stroke-linecap="round" stroke-width="1.5" d="M3 10h18M3 18h18" opacity=".5"/>',
    linear:
      '<path fill="none" stroke="currentColor" stroke-linecap="round" stroke-width="1.5" d="M3 6h18M3 10h18M3 14h18M3 18h18"/>',
    bold:
      '<path fill="currentColor" d="M3 5h18a1 1 0 1 1 0 2H3a1 1 0 1 1 0-2m0 4h18a1 1 0 1 1 0 2H3a1 1 0 1 1 0-2m0 4h18a1 1 0 1 1 0 2H3a1 1 0 1 1 0-2m0 4h18a1 1 0 1 1 0 2H3a1 1 0 1 1 0-2"/>',
  },
  'custom-sigma': {
    'bold-duotone':
      '<path fill="currentColor" d="M18.25 4H5.75a1 1 0 0 0-.77 1.64L10.3 12l-5.32 6.36A1 1 0 0 0 5.75 20h12.5a1 1 0 0 0 1-1v-2a1 1 0 1 0-2 0v1H7.9l4.46-5.36a1 1 0 0 0 0-1.28L7.9 6h9.35v1a1 1 0 1 0 2 0V5a1 1 0 0 0-1-1" opacity=".5"/><path fill="currentColor" d="M5.75 4a1 1 0 0 0-.77 1.64L10.3 12l-5.32 6.36A1 1 0 0 0 5.75 20h6.5a1 1 0 1 0 0-2H7.9l4.46-5.36a1 1 0 0 0 0-1.28L7.9 6h4.35a1 1 0 1 0 0-2z"/>',
    'line-duotone':
      '<path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5" d="M18 7V4.5H5.5l6.5 7.5-6.5 7.5H18V17"/><path fill="none" stroke="currentColor" stroke-linecap="round" stroke-width="1.5" d="M13 4.5h5M13 19.5h5" opacity=".4"/>',
    linear:
      '<path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5" d="M18 7V4.5H5.5l6.5 7.5-6.5 7.5H18V17"/>',
    bold:
      '<path fill="currentColor" d="M18.25 4H5.75a1 1 0 0 0-.77 1.64L10.3 12l-5.32 6.36A1 1 0 0 0 5.75 20h12.5a1 1 0 0 0 1-1v-2a1 1 0 1 0-2 0v1H7.9l4.46-5.36a1 1 0 0 0 0-1.28L7.9 6h9.35v1a1 1 0 1 0 2 0V5a1 1 0 0 0-1-1"/>',
  },
  'custom-heading-1': {
    'bold-duotone':
      '<path fill="currentColor" d="M4 5a1 1 0 0 1 1 1v5h5V6a1 1 0 1 1 2 0v12a1 1 0 1 1-2 0v-5H5v5a1 1 0 1 1-2 0V6a1 1 0 0 1 1-1"/><path fill="currentColor" d="M18.5 9a1 1 0 0 1 1 1v8a1 1 0 1 1-2 0v-5.7l-.85.57a1 1 0 1 1-1.1-1.66l2.4-1.6a1 1 0 0 1 .55-.61" opacity=".5"/>',
    'line-duotone':
      '<path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5" d="M4 6v12m7-12v12M4 12h7"/><path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5" d="M16 11.5L18.5 10v8" opacity=".5"/>',
    linear:
      '<path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5" d="M4 6v12m7-12v12M4 12h7m5-.5L18.5 10v8"/>',
    bold:
      '<path fill="currentColor" d="M4 5a1 1 0 0 1 1 1v5h5V6a1 1 0 1 1 2 0v12a1 1 0 1 1-2 0v-5H5v5a1 1 0 1 1-2 0V6a1 1 0 0 1 1-1m14.5 4a1 1 0 0 1 1 1v8a1 1 0 1 1-2 0v-5.7l-.85.57a1 1 0 1 1-1.1-1.66l2.4-1.6A1 1 0 0 1 18.5 9"/>',
  },
  'custom-heading-2': {
    'bold-duotone':
      '<path fill="currentColor" d="M4 5a1 1 0 0 1 1 1v5h5V6a1 1 0 1 1 2 0v12a1 1 0 1 1-2 0v-5H5v5a1 1 0 1 1-2 0V6a1 1 0 0 1 1-1"/><path fill="currentColor" d="M17.5 9.25c1.8 0 3.25 1.25 3.25 2.85 0 .92-.45 1.7-1.25 2.38L17.4 16.3h2.6a.95.95 0 1 1 0 1.9h-5.15a.95.95 0 0 1-.62-1.67l3.9-3.3c.48-.4.72-.73.72-1.13 0-.55-.55-.95-1.35-.95-.65 0-1.15.27-1.45.7a.95.95 0 1 1-1.56-1.08c.63-.91 1.72-1.52 3.01-1.52" opacity=".5"/>',
    'line-duotone':
      '<path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5" d="M4 6v12m7-12v12M4 12h7"/><path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5" d="M15 12a2.25 2.25 0 0 1 4.5 0c0 1.1-.6 1.85-1.7 2.75L15 18h5" opacity=".5"/>',
    linear:
      '<path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5" d="M4 6v12m7-12v12M4 12h7m4 0a2.25 2.25 0 0 1 4.5 0c0 1.1-.6 1.85-1.7 2.75L15 18h5"/>',
    bold:
      '<path fill="currentColor" d="M4 5a1 1 0 0 1 1 1v5h5V6a1 1 0 1 1 2 0v12a1 1 0 1 1-2 0v-5H5v5a1 1 0 1 1-2 0V6a1 1 0 0 1 1-1m13.5 4.25c1.8 0 3.25 1.25 3.25 2.85 0 .92-.45 1.7-1.25 2.38L17.4 16.3h2.6a.95.95 0 1 1 0 1.9h-5.15a.95.95 0 0 1-.62-1.67l3.9-3.3c.48-.4.72-.73.72-1.13 0-.55-.55-.95-1.35-.95-.65 0-1.15.27-1.45.7a.95.95 0 1 1-1.56-1.08c.63-.91 1.72-1.52 3.01-1.52"/>',
  },
  'custom-heading-3': {
    'bold-duotone':
      '<path fill="currentColor" d="M4 5a1 1 0 0 1 1 1v5h5V6a1 1 0 1 1 2 0v12a1 1 0 1 1-2 0v-5H5v5a1 1 0 1 1-2 0V6a1 1 0 0 1 1-1"/><path fill="currentColor" d="M17.4 9.25c1.75 0 3.1 1.07 3.1 2.48 0 .8-.45 1.48-1.14 1.9.88.43 1.44 1.21 1.44 2.17 0 1.54-1.45 2.7-3.4 2.7-1.32 0-2.46-.53-3.12-1.43a.95.95 0 1 1 1.54-1.12c.34.47.9.7 1.58.7.87 0 1.5-.38 1.5-.9 0-.55-.56-.95-1.45-.95h-.55a.9.9 0 0 1 0-1.8h.45c.78 0 1.25-.36 1.25-.85 0-.48-.52-.85-1.2-.85-.62 0-1.12.22-1.42.6a.95.95 0 1 1-1.48-1.18c.62-.78 1.66-1.47 2.9-1.47" opacity=".5"/>',
    'line-duotone':
      '<path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5" d="M4 6v12m7-12v12M4 12h7"/><path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5" d="M15.25 11.25c.4-.8 1.25-1.25 2.25-1.25 1.38 0 2.25.75 2.25 1.85 0 1-.82 1.85-2 1.85h-.5m.5 0c1.38 0 2.25.85 2.25 2 0 1.25-1 2.05-2.5 2.05-1.1 0-1.95-.45-2.4-1.25" opacity=".5"/>',
    linear:
      '<path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5" d="M4 6v12m7-12v12M4 12h7m4.25-.75c.4-.8 1.25-1.25 2.25-1.25 1.38 0 2.25.75 2.25 1.85 0 1-.82 1.85-2 1.85h-.5m.5 0c1.38 0 2.25.85 2.25 2 0 1.25-1 2.05-2.5 2.05-1.1 0-1.95-.45-2.4-1.25"/>',
    bold:
      '<path fill="currentColor" d="M4 5a1 1 0 0 1 1 1v5h5V6a1 1 0 1 1 2 0v12a1 1 0 1 1-2 0v-5H5v5a1 1 0 1 1-2 0V6a1 1 0 0 1 1-1m13.4 4.25c1.75 0 3.1 1.07 3.1 2.48 0 .8-.45 1.48-1.14 1.9.88.43 1.44 1.21 1.44 2.17 0 1.54-1.45 2.7-3.4 2.7-1.32 0-2.46-.53-3.12-1.43a.95.95 0 1 1 1.54-1.12c.34.47.9.7 1.58.7.87 0 1.5-.38 1.5-.9 0-.55-.56-.95-1.45-.95h-.55a.9.9 0 0 1 0-1.8h.45c.78 0 1.25-.36 1.25-.85 0-.48-.52-.85-1.2-.85-.62 0-1.12.22-1.42.6a.95.95 0 1 1-1.48-1.18c.62-.78 1.66-1.47 2.9-1.47"/>',
  },
}

// Non-glyph helper exports from @lucide/svelte (handled directly by LucideCompatIcon).
const NON_GLYPH_EXPORTS = new Set(['Icon', 'LucideIconNode'])

function walk(dir, out = []) {
  if (!existsSync(dir)) return out
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name)
    if (entry.isDirectory()) walk(full, out)
    else if (/\.(svelte|ts|js|mjs)$/.test(entry.name)) out.push(full)
  }
  return out
}

function scanUsedLucideSymbols() {
  const dirs = [
    resolve(FRONTEND_ROOT, 'src'),
    resolve(FRONTEND_ROOT, 'catalog'),
    resolve(FRONTEND_ROOT, 'tests'),
  ]
  const used = new Set()
  const re = /import\s+(type\s+)?\{([^}]*)\}\s*from\s*['"]@lucide\/svelte(?:\/[^'"]*)?['"]/g
  for (const dir of dirs) {
    for (const file of walk(dir)) {
      const rel = file.slice(FRONTEND_ROOT.length)
      if (rel.startsWith('src/lib/ui/icons/')) continue
      const source = readFileSync(file, 'utf8')
      if (!source.includes('@lucide/svelte')) continue
      for (const match of source.matchAll(re)) {
        const isTypeImport = Boolean(match[1])
        for (const raw of match[2].split(',')) {
          const cleaned = raw.trim()
          if (!cleaned || cleaned.startsWith('type ')) continue
          if (isTypeImport) continue
          const name = cleaned.split(/\s+as\s+/)[0].trim()
          if (!name || NON_GLYPH_EXPORTS.has(name)) continue
          used.add(name)
        }
      }
    }
  }
  return [...used].sort()
}

const ALLOWED_SVG_TAGS = new Set([
  'path', 'circle', 'rect', 'line', 'polyline', 'polygon', 'ellipse', 'g', 'defs', 'clipPath', 'mask',
])

function sanitizeSvgBody(body, label) {
  if (typeof body !== 'string' || !body.trim()) {
    throw new Error(`Empty SVG body for ${label}`)
  }
  if (/<(?:script|foreignObject|iframe|object|embed|style)\b/i.test(body) || /\bon[a-z]+\s*=/i.test(body) || /javascript:/i.test(body)) {
    throw new Error(`Unsafe SVG markup detected in ${label}`)
  }
  for (const match of body.matchAll(/<\/?([a-zA-Z][\w:-]*)\b/g)) {
    const tag = match[1]
    if (!ALLOWED_SVG_TAGS.has(tag)) {
      throw new Error(`Unexpected SVG tag <${tag}> in ${label}`)
    }
  }
  return body
    .replace(/>\s+</g, '><')
    .replace(/(\d+\.\d{3,})/g, (_, num) => {
      const rounded = Number(num).toFixed(2).replace(/\.?0+$/, '')
      return rounded.startsWith('0.') ? rounded.slice(1) : rounded
    })
    .trim()
}

function resolveSolarEntry(solar, key, depth = 0) {
  if (depth > 8) return null
  if (solar.icons[key]) return solar.icons[key]
  const alias = solar.aliases?.[key]
  if (alias?.parent) return resolveSolarEntry(solar, alias.parent, depth + 1)
  return null
}

function extractSolarTuple(solar, baseName) {
  if (CUSTOM_SOLAR_GLYPHS[baseName]) {
    const custom = CUSTOM_SOLAR_GLYPHS[baseName]
    return VARIANTS.map(variant => sanitizeSvgBody(custom[variant], `${baseName}:${variant}`))
  }
  const tuple = []
  const fallbacks = []
  for (const variant of VARIANTS) {
    let found = null
    let usedVariant = null
    for (const candidate of FALLBACK_ORDER[variant]) {
      const entry = resolveSolarEntry(solar, `${baseName}-${candidate}`)
      if (entry?.body) {
        found = entry.body
        usedVariant = candidate
        break
      }
    }
    if (!found) {
      throw new Error(`Solar icon "${baseName}" is missing in @iconify-json/solar for variant "${variant}"`)
    }
    if (usedVariant !== variant) {
      fallbacks.push(`${baseName}:${variant}->${usedVariant}`)
    }
    tuple.push(sanitizeSvgBody(found, `${baseName}-${usedVariant}`))
  }
  return { tuple, fallbacks }
}

function buildSolarDataSource(uniqueBases, tuplesByBase) {
  const lines = [
    '// Generated by scripts/sync-solar-icons.mjs — do not edit by hand.',
    '// Offline Solar icon SVG paths (viewBox="0 0 24 24") for Edzet\'s used icons only.',
    "import type { IconVariant } from '../../appearance/iconVariant.svelte'",
    '',
    'export const SOLAR_VARIANT_INDEX: Record<IconVariant, 0 | 1 | 2 | 3> = {',
    "  'bold-duotone': 0,",
    "  'line-duotone': 1,",
    "  linear: 2,",
    "  bold: 3,",
    '}',
    '',
    'export type SolarIconTuple = readonly [boldDuotone: string, lineDuotone: string, linear: string, bold: string]',
    '',
    'export const SOLAR_ICONS = {',
  ]
  for (const base of uniqueBases) {
    const tuple = tuplesByBase.get(base)
    lines.push(`  ${JSON.stringify(base)}: [${tuple.map(s => JSON.stringify(s)).join(', ')}],`)
  }
  lines.push('} as const satisfies Record<string, SolarIconTuple>')
  lines.push('')
  lines.push('export type SolarIconId = keyof typeof SOLAR_ICONS')
  lines.push('')
  return lines.join('\n')
}

function buildSolarExportsSource(usedSymbols) {
  const lines = [
    '// Generated by scripts/sync-solar-icons.mjs — do not edit by hand.',
    '// Drop-in offline Solar icon exports aliased as @lucide/svelte.',
    "import type { Component as SvelteComponent } from 'svelte'",
    "import LucideCompatIcon, { type LucideIconNode } from './LucideCompatIcon.svelte'",
    "import SolarIcon, { type SolarIconProps } from './SolarIcon.svelte'",
    "import type { SolarIconId } from './solarData'",
    '',
    'export { LucideCompatIcon as Icon, type LucideIconNode }',
    "export type SolarIconComponent = SvelteComponent<Omit<SolarIconProps, 'name'>>",
    '',
    'function createSolarIcon(name: SolarIconId): SolarIconComponent {',
    '  return ((target: unknown, props: Record<string, unknown> = {}) => {',
    '    const merged = new Proxy(props, {',
    '      get(source, key, receiver) {',
    "        if (key === 'name') return name",
    '        return Reflect.get(source, key, receiver)',
    '      },',
    '      has(source, key) {',
    "        return key === 'name' || Reflect.has(source, key)",
    '      },',
    '      ownKeys(source) {',
    '        const keys = Reflect.ownKeys(source)',
    "        return keys.includes('name') ? keys : ['name', ...keys]",
    '      },',
    '      getOwnPropertyDescriptor(source, key) {',
    "        if (key === 'name') return { configurable: true, enumerable: true, value: name }",
    '        return Reflect.getOwnPropertyDescriptor(source, key)',
    '      },',
    '    })',
    '    return (SolarIcon as unknown as (a: unknown, p: Record<string, unknown>) => unknown)(target, merged)',
    '  }) as unknown as SolarIconComponent',
    '}',
    '',
  ]
  for (const symbol of usedSymbols) {
    const base = LUCIDE_TO_SOLAR[symbol]
    lines.push(`export const ${symbol}: SolarIconComponent = createSolarIcon(${JSON.stringify(base)})`)
  }
  lines.push('')
  return lines.join('\n')
}

function main() {
  const solar = require('@iconify-json/solar/icons.json')
  const usedSymbols = scanUsedLucideSymbols()

  const missing = usedSymbols.filter(sym => !Object.hasOwn(LUCIDE_TO_SOLAR, sym))
  if (missing.length) {
    console.error(`Unmapped Lucide icons (${missing.length}): ${missing.join(', ')}`)
    console.error('Add each icon to LUCIDE_TO_SOLAR in frontend/scripts/sync-solar-icons.mjs and rerun npm run sync:solar.')
    process.exit(1)
  }

  const uniqueBases = [...new Set(usedSymbols.map(sym => LUCIDE_TO_SOLAR[sym]))].sort()
  const tuplesByBase = new Map()
  const allFallbacks = []
  for (const base of uniqueBases) {
    if (CUSTOM_SOLAR_GLYPHS[base]) {
      tuplesByBase.set(base, extractSolarTuple(solar, base))
    } else {
      const { tuple, fallbacks } = extractSolarTuple(solar, base)
      tuplesByBase.set(base, tuple)
      allFallbacks.push(...fallbacks)
    }
  }

  const dataSource = buildSolarDataSource(uniqueBases, tuplesByBase)
  const exportsSource = buildSolarExportsSource(usedSymbols)

  if (CHECK_ONLY) {
    const problems = []
    if (!existsSync(DATA_PATH) || readFileSync(DATA_PATH, 'utf8') !== dataSource) {
      problems.push('src/lib/ui/icons/solarData.ts is out of date')
    }
    if (!existsSync(EXPORTS_PATH) || readFileSync(EXPORTS_PATH, 'utf8') !== exportsSource) {
      problems.push('src/lib/ui/icons/solarExports.ts is out of date')
    }
    if (problems.length) {
      for (const p of problems) console.error('ERROR:', p)
      console.error('Run `npm run sync:solar --prefix frontend` to regenerate.')
      process.exit(1)
    }
    console.log(
      `Solar icons OK · ${usedSymbols.length} symbols -> ${uniqueBases.length} unique glyphs × 4 variants`
      + (allFallbacks.length ? ` (${allFallbacks.length} variant fallbacks)` : ' (0 fallbacks)'),
    )
    return
  }

  mkdirSync(dirname(DATA_PATH), { recursive: true })
  writeFileSync(DATA_PATH, dataSource)
  writeFileSync(EXPORTS_PATH, exportsSource)
  console.log(
    `Generated Solar icons · ${usedSymbols.length} symbols -> ${uniqueBases.length} unique glyphs × 4 variants`
    + (allFallbacks.length ? ` (${allFallbacks.length} variant fallbacks: ${allFallbacks.join(', ')})` : ' (0 fallbacks)'),
  )
}

main()
