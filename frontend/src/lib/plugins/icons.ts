// Resolves the Lucide icon names plugins declare. A curated list keeps the
// bundle small; unknown names get the fallback.
import {
  Puzzle, Sparkles, Palette, Type, Gauge, ListTree, Languages, Blocks, FolderKanban, PenLine,
  MessageSquareQuote, Presentation, Table, Table2, Sheet, ChartColumn, ChartLine, ChartPie, Image, Video,
  Music, Film, Camera, FileText, FileCode, File, Files, Folder, FolderOpen, Book, BookOpen, Bookmark, Calendar, Clock,
  Timer, Check, CheckCheck, ListChecks, List, ListOrdered, Hash, Heading, Quote, Code, Braces, Terminal,
  Database, Globe, Link, Share2, Send, Upload, Download, Printer, Save, Copy, Clipboard, Scissors, Pencil,
  Highlighter, Eraser, Brush, Wand, WandSparkles, Bot, Brain, Lightbulb, Zap, Star, Heart, Flag, Tag, Tags,
  Bell, Mail, MessageSquare, MessageCircle, User, Users, Settings, SlidersHorizontal, Wrench, Search, Filter,
  Eye, EyeOff, Lock, Shield, ShieldCheck, Key, Play, Pause, Square, SquareCheck, Circle, CircleDot, Info, TriangleAlert,
  CircleHelp, Plus, Minus, X, ArrowRight, ArrowLeft, RefreshCw, RotateCcw, Maximize2, Columns2, PanelLeft,
  PanelRight, LayoutGrid, LayoutList, Map, Mic, MicOff, AudioLines, LoaderCircle, Volume2, Headphones, Calculator, Sigma, Target, Rocket,
  Package, Archive, Trash2, Newspaper, GraduationCap, Feather, NotebookPen, SpellCheck, Moon, Sun
} from '@lucide/svelte'

const icons = {
  Puzzle, Sparkles, Palette, Type, Gauge, ListTree, Languages, Blocks, FolderKanban, PenLine,
  MessageSquareQuote, Presentation, Table, Table2, Sheet, ChartColumn, ChartLine, ChartPie, Image, Video,
  Music, Film, Camera, FileText, FileCode, File, Files, Folder, FolderOpen, Book, BookOpen, Bookmark, Calendar, Clock,
  Timer, Check, CheckCheck, ListChecks, List, ListOrdered, Hash, Heading, Quote, Code, Braces, Terminal,
  Database, Globe, Link, Share2, Send, Upload, Download, Printer, Save, Copy, Clipboard, Scissors, Pencil,
  Highlighter, Eraser, Brush, Wand, WandSparkles, Bot, Brain, Lightbulb, Zap, Star, Heart, Flag, Tag, Tags,
  Bell, Mail, MessageSquare, MessageCircle, User, Users, Settings, SlidersHorizontal, Wrench, Search, Filter,
  Eye, EyeOff, Lock, Shield, ShieldCheck, Key, Play, Pause, Square, SquareCheck, Circle, CircleDot, Info, TriangleAlert,
  CircleHelp, Plus, Minus, X, ArrowRight, ArrowLeft, RefreshCw, RotateCcw, Maximize2, Columns2, PanelLeft,
  PanelRight, LayoutGrid, LayoutList, Map, Mic, MicOff, AudioLines, LoaderCircle, Volume2, Headphones, Calculator, Sigma, Target, Rocket,
  Package, Archive, Trash2, Newspaper, GraduationCap, Feather, NotebookPen, SpellCheck, Moon, Sun
}

export type PluginIconComponent = typeof Puzzle

const normalize = (name: string) => name.toLowerCase().replace(/[^a-z0-9]/g, '')
const byName = new globalThis.Map<string, PluginIconComponent>(
  Object.entries(icons).map(([name, icon]) => [normalize(name), icon]))

/** The names a manifest can use, in PascalCase. kebab-case works too. */
export const PLUGIN_ICON_NAMES: readonly string[] = Object.keys(icons)

export function resolvePluginIcon(name?: string, fallback = 'Puzzle'): PluginIconComponent {
  return (name ? byName.get(normalize(name)) : undefined) ?? byName.get(normalize(fallback)) ?? Puzzle
}
