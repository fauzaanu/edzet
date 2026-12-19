// Metadata catalog for all registered spreadsheet functions, plus cursor-aware
// context parsing for formula bar autocomplete and live signature hints.
import { normalizeFunctionName } from './formula'

export type FormulaCategory =
  | 'Aggregation'
  | 'Lookup'
  | 'Logical'
  | 'Date & Time'
  | 'Text'
  | 'Math'
  | 'Statistics'
  | 'Financial'
  | 'Dynamic Array'
  | 'Lambda'
  | 'Sparkline'
  | 'Script'

export interface FormulaParam {
  name: string
  optional?: boolean
}

export interface FormulaEntry {
  name: string
  category: FormulaCategory
  params: FormulaParam[]
  summary: string
}

export interface AutocompleteContext {
  prefix: string
  tokenStart: number
  tokenEnd: number
  matches: FormulaEntry[]
}

export interface SignatureContext {
  entry: FormulaEntry
  activeParamIndex: number
}

export interface FormulaContext {
  autocomplete: AutocompleteContext | null
  signature: SignatureContext | null
}

const p = (name: string): FormulaParam => ({ name })
const opt = (name: string): FormulaParam => ({ name, optional: true })

export const FORMULA_CATALOG: readonly FormulaEntry[] = [
  // -------------------------------------------------------------- Aggregation
  { name: 'SUM', category: 'Aggregation', params: [p('number1'), opt('number2, ...')], summary: 'Adds all numbers in the arguments or ranges.' },
  { name: 'AVERAGE', category: 'Aggregation', params: [p('number1'), opt('number2, ...')], summary: 'Returns the arithmetic mean of numeric values.' },
  { name: 'MIN', category: 'Aggregation', params: [p('number1'), opt('number2, ...')], summary: 'Returns the smallest number in the arguments.' },
  { name: 'MAX', category: 'Aggregation', params: [p('number1'), opt('number2, ...')], summary: 'Returns the largest number in the arguments.' },
  { name: 'COUNT', category: 'Aggregation', params: [p('value1'), opt('value2, ...')], summary: 'Counts cells and arguments containing numbers.' },
  { name: 'COUNTA', category: 'Aggregation', params: [p('value1'), opt('value2, ...')], summary: 'Counts non-empty cells and values.' },
  { name: 'COUNTBLANK', category: 'Aggregation', params: [p('range')], summary: 'Counts empty cells in a range.' },
  { name: 'COUNTIF', category: 'Aggregation', params: [p('range'), p('criteria')], summary: 'Counts cells matching a single condition.' },
  { name: 'COUNTIFS', category: 'Aggregation', params: [p('criteria_range1'), p('criteria1'), opt('criteria_range2, criteria2, ...')], summary: 'Counts cells matching all specified conditions.' },
  { name: 'SUMIF', category: 'Aggregation', params: [p('range'), p('criteria'), opt('sum_range')], summary: 'Sums cells matching a single condition.' },
  { name: 'SUMIFS', category: 'Aggregation', params: [p('sum_range'), p('criteria_range1'), p('criteria1'), opt('criteria_range2, criteria2, ...')], summary: 'Sums cells matching all specified conditions.' },
  { name: 'AVERAGEIF', category: 'Aggregation', params: [p('range'), p('criteria'), opt('average_range')], summary: 'Averages cells matching a single condition.' },
  { name: 'AVERAGEIFS', category: 'Aggregation', params: [p('average_range'), p('criteria_range1'), p('criteria1'), opt('criteria_range2, criteria2, ...')], summary: 'Averages cells matching all specified conditions.' },
  { name: 'MINIFS', category: 'Aggregation', params: [p('min_range'), p('criteria_range1'), p('criteria1'), opt('criteria_range2, criteria2, ...')], summary: 'Returns the minimum value among cells matching all conditions.' },
  { name: 'MAXIFS', category: 'Aggregation', params: [p('max_range'), p('criteria_range1'), p('criteria1'), opt('criteria_range2, criteria2, ...')], summary: 'Returns the maximum value among cells matching all conditions.' },
  { name: 'SUMPRODUCT', category: 'Aggregation', params: [p('array1'), opt('array2, ...')], summary: 'Multiplies corresponding array elements and returns their sum.' },
  { name: 'SUBTOTAL', category: 'Aggregation', params: [p('function_num'), p('ref1'), opt('ref2, ...')], summary: 'Computes an aggregate (1–11 or 101–111) across ranges, skipping nested subtotals.' },

  // ------------------------------------------------------------------- Lookup
  { name: 'VLOOKUP', category: 'Lookup', params: [p('lookup_value'), p('table_array'), p('col_index_num'), opt('range_lookup')], summary: 'Looks up a value in the first column and returns a cell from the same row.' },
  { name: 'HLOOKUP', category: 'Lookup', params: [p('lookup_value'), p('table_array'), p('row_index_num'), opt('range_lookup')], summary: 'Looks up a value in the first row and returns a cell from the same column.' },
  { name: 'XLOOKUP', category: 'Lookup', params: [p('lookup_value'), p('lookup_array'), p('return_array'), opt('if_not_found'), opt('match_mode'), opt('search_mode')], summary: 'Searches a range or array and returns the corresponding item from another range.' },
  { name: 'LOOKUP', category: 'Lookup', params: [p('lookup_value'), p('lookup_vector'), opt('result_vector')], summary: 'Finds an approximate match in a sorted vector or array.' },
  { name: 'INDEX', category: 'Lookup', params: [p('array'), p('row_num'), opt('col_num')], summary: 'Returns the value or reference at a row and column position in a range.' },
  { name: 'MATCH', category: 'Lookup', params: [p('lookup_value'), p('lookup_array'), opt('match_type')], summary: 'Returns the 1-based position of an item in a row or column.' },
  { name: 'XMATCH', category: 'Lookup', params: [p('lookup_value'), p('lookup_array'), opt('match_mode'), opt('search_mode')], summary: 'Returns the 1-based position of an item with exact, wildcard, or binary search.' },
  { name: 'CHOOSE', category: 'Lookup', params: [p('index_num'), p('value1'), opt('value2, ...')], summary: 'Selects a value from a list by its 1-based index.' },
  { name: 'ROW', category: 'Lookup', params: [opt('reference')], summary: 'Returns the 1-based row number of a reference or the current cell.' },
  { name: 'COLUMN', category: 'Lookup', params: [opt('reference')], summary: 'Returns the 1-based column number of a reference or the current cell.' },
  { name: 'ROWS', category: 'Lookup', params: [p('array')], summary: 'Returns the number of rows in a reference or array.' },
  { name: 'COLUMNS', category: 'Lookup', params: [p('array')], summary: 'Returns the number of columns in a reference or array.' },
  { name: 'OFFSET', category: 'Lookup', params: [p('reference'), p('rows'), p('cols'), opt('height'), opt('width')], summary: 'Returns a reference shifted by a given number of rows and columns.' },
  { name: 'INDIRECT', category: 'Lookup', params: [p('ref_text'), opt('a1')], summary: 'Returns the reference specified by a text string.' },
  { name: 'ADDRESS', category: 'Lookup', params: [p('row_num'), p('col_num'), opt('abs_num'), opt('a1'), opt('sheet_text')], summary: 'Builds a cell reference as text from row and column numbers.' },

  // ------------------------------------------------------------------ Logical
  { name: 'IF', category: 'Logical', params: [p('logical_test'), p('value_if_true'), opt('value_if_false')], summary: 'Returns one value when a condition is true and another when false.' },
  { name: 'IFS', category: 'Logical', params: [p('logical_test1'), p('value_if_true1'), opt('logical_test2, value_if_true2, ...')], summary: 'Evaluates multiple conditions in order and returns the first match.' },
  { name: 'SWITCH', category: 'Logical', params: [p('expression'), p('value1'), p('result1'), opt('value2, result2, ...'), opt('default')], summary: 'Matches an expression against a list of values and returns the corresponding result.' },
  { name: 'AND', category: 'Logical', params: [p('logical1'), opt('logical2, ...')], summary: 'Returns TRUE if all arguments evaluate to TRUE.' },
  { name: 'OR', category: 'Logical', params: [p('logical1'), opt('logical2, ...')], summary: 'Returns TRUE if any argument evaluates to TRUE.' },
  { name: 'XOR', category: 'Logical', params: [p('logical1'), opt('logical2, ...')], summary: 'Returns TRUE when an odd number of arguments are TRUE.' },
  { name: 'NOT', category: 'Logical', params: [p('logical')], summary: 'Reverses the logical value of its argument.' },
  { name: 'IFERROR', category: 'Logical', params: [p('value'), p('value_if_error')], summary: 'Returns a fallback value if the expression evaluates to an error.' },
  { name: 'IFNA', category: 'Logical', params: [p('value'), p('value_if_na')], summary: 'Returns a fallback value if the expression evaluates to #N/A.' },
  { name: 'ISBLANK', category: 'Logical', params: [p('value')], summary: 'Returns TRUE if the referenced cell is empty.' },
  { name: 'ISNUMBER', category: 'Logical', params: [p('value')], summary: 'Returns TRUE if the value is a number.' },
  { name: 'ISTEXT', category: 'Logical', params: [p('value')], summary: 'Returns TRUE if the value is text.' },
  { name: 'ISLOGICAL', category: 'Logical', params: [p('value')], summary: 'Returns TRUE if the value is TRUE or FALSE.' },
  { name: 'ISERROR', category: 'Logical', params: [p('value')], summary: 'Returns TRUE if the value is any error.' },
  { name: 'ISNA', category: 'Logical', params: [p('value')], summary: 'Returns TRUE if the value is the #N/A error.' },
  { name: 'ISERR', category: 'Logical', params: [p('value')], summary: 'Returns TRUE if the value is any error except #N/A.' },
  { name: 'ERROR.TYPE', category: 'Logical', params: [p('error_val')], summary: 'Returns the numeric code corresponding to an error value.' },
  { name: 'NA', category: 'Logical', params: [], summary: 'Returns the #N/A error value.' },

  // -------------------------------------------------------------- Date & Time
  { name: 'DATE', category: 'Date & Time', params: [p('year'), p('month'), p('day')], summary: 'Creates a date serial number from year, month, and day.' },
  { name: 'DATEVALUE', category: 'Date & Time', params: [p('date_text')], summary: 'Converts a date string into a date serial number.' },
  { name: 'TIME', category: 'Date & Time', params: [p('hour'), p('minute'), p('second')], summary: 'Returns a fractional day serial for a given time.' },
  { name: 'TIMEVALUE', category: 'Date & Time', params: [p('time_text')], summary: 'Converts a time string into a fractional day serial.' },
  { name: 'TODAY', category: 'Date & Time', params: [], summary: 'Returns the current date as a serial number.' },
  { name: 'NOW', category: 'Date & Time', params: [], summary: 'Returns the current date and time as a serial number.' },
  { name: 'YEAR', category: 'Date & Time', params: [p('serial_number')], summary: 'Extracts the four-digit year from a date.' },
  { name: 'MONTH', category: 'Date & Time', params: [p('serial_number')], summary: 'Extracts the month (1–12) from a date.' },
  { name: 'DAY', category: 'Date & Time', params: [p('serial_number')], summary: 'Extracts the day of the month (1–31) from a date.' },
  { name: 'HOUR', category: 'Date & Time', params: [p('serial_number')], summary: 'Extracts the hour (0–23) from a time serial.' },
  { name: 'MINUTE', category: 'Date & Time', params: [p('serial_number')], summary: 'Extracts the minute (0–59) from a time serial.' },
  { name: 'SECOND', category: 'Date & Time', params: [p('serial_number')], summary: 'Extracts the second (0–59) from a time serial.' },
  { name: 'WEEKDAY', category: 'Date & Time', params: [p('serial_number'), opt('return_type')], summary: 'Returns the day of the week as a number.' },
  { name: 'ISOWEEKNUM', category: 'Date & Time', params: [p('date')], summary: 'Returns the ISO 8601 week number of the year for a date.' },
  { name: 'WEEKNUM', category: 'Date & Time', params: [p('serial_number'), opt('return_type')], summary: 'Returns the week number of the year for a date.' },
  { name: 'EDATE', category: 'Date & Time', params: [p('start_date'), p('months')], summary: 'Returns the date a given number of months before or after start_date.' },
  { name: 'EOMONTH', category: 'Date & Time', params: [p('start_date'), p('months')], summary: 'Returns the last day of the month offset by the given months.' },
  { name: 'DATEDIF', category: 'Date & Time', params: [p('start_date'), p('end_date'), p('unit')], summary: 'Calculates days, months, or years between two dates ("Y", "M", "D", "MD", "YM", "YD").' },
  { name: 'DAYS', category: 'Date & Time', params: [p('end_date'), p('start_date')], summary: 'Returns the number of days between two dates.' },
  { name: 'NETWORKDAYS', category: 'Date & Time', params: [p('start_date'), p('end_date'), opt('holidays')], summary: 'Returns whole working days between two dates (excluding Sat/Sun and holidays).' },
  { name: 'NETWORKDAYS.INTL', category: 'Date & Time', params: [p('start_date'), p('end_date'), opt('weekend'), opt('holidays')], summary: 'Returns whole working days between two dates with custom weekend days.' },
  { name: 'WORKDAY', category: 'Date & Time', params: [p('start_date'), p('days'), opt('holidays')], summary: 'Returns the date a given number of working days before or after start_date.' },
  { name: 'WORKDAY.INTL', category: 'Date & Time', params: [p('start_date'), p('days'), opt('weekend'), opt('holidays')], summary: 'Returns a working-day offset date with custom weekend days.' },
  { name: 'YEARFRAC', category: 'Date & Time', params: [p('start_date'), p('end_date'), opt('basis')], summary: 'Returns the fraction of a year represented by the days between two dates.' },

  // --------------------------------------------------------------------- Text
  { name: 'CONCAT', category: 'Text', params: [p('text1'), opt('text2, ...')], summary: 'Joins text from multiple values or ranges into one string.' },
  { name: 'TEXTJOIN', category: 'Text', params: [p('delimiter'), p('ignore_empty'), p('text1'), opt('text2, ...')], summary: 'Joins text values using a delimiter, optionally skipping empty cells.' },
  { name: 'TEXT', category: 'Text', params: [p('value'), p('format_text')], summary: 'Formats a number or date as text using a format pattern.' },
  { name: 'VALUE', category: 'Text', params: [p('text')], summary: 'Converts a numeric text string into a number.' },
  { name: 'NUMBERVALUE', category: 'Text', params: [p('text'), opt('decimal_separator'), opt('group_separator')], summary: 'Converts locale-formatted numeric text into a number.' },
  { name: 'LEN', category: 'Text', params: [p('text')], summary: 'Returns the number of characters in a text string.' },
  { name: 'TRIM', category: 'Text', params: [p('text')], summary: 'Removes leading, trailing, and repeated internal spaces.' },
  { name: 'CLEAN', category: 'Text', params: [p('text')], summary: 'Removes non-printable ASCII control characters from text.' },
  { name: 'LEFT', category: 'Text', params: [p('text'), opt('num_chars')], summary: 'Returns the leftmost characters from a text string.' },
  { name: 'RIGHT', category: 'Text', params: [p('text'), opt('num_chars')], summary: 'Returns the rightmost characters from a text string.' },
  { name: 'MID', category: 'Text', params: [p('text'), p('start_num'), p('num_chars')], summary: 'Extracts a substring starting at a 1-based character position.' },
  { name: 'LOWER', category: 'Text', params: [p('text')], summary: 'Converts text to lowercase.' },
  { name: 'UPPER', category: 'Text', params: [p('text')], summary: 'Converts text to uppercase.' },
  { name: 'PROPER', category: 'Text', params: [p('text')], summary: 'Capitalizes the first letter of each word in text.' },
  { name: 'FIND', category: 'Text', params: [p('find_text'), p('within_text'), opt('start_num')], summary: 'Finds the 1-based position of a substring (case-sensitive).' },
  { name: 'SEARCH', category: 'Text', params: [p('find_text'), p('within_text'), opt('start_num')], summary: 'Finds the 1-based position of a substring (case-insensitive, wildcards allowed).' },
  { name: 'SUBSTITUTE', category: 'Text', params: [p('text'), p('old_text'), p('new_text'), opt('instance_num')], summary: 'Replaces occurrences of old_text with new_text.' },
  { name: 'REPLACE', category: 'Text', params: [p('old_text'), p('start_num'), p('num_chars'), p('new_text')], summary: 'Replaces part of a text string by character position and length.' },
  { name: 'REPT', category: 'Text', params: [p('text'), p('number_times')], summary: 'Repeats text a specified number of times.' },
  { name: 'SPLIT', category: 'Text', params: [p('text'), p('delimiter'), opt('split_by_each'), opt('remove_empty_text')], summary: 'Splits text into horizontal cells around a delimiter.' },
  { name: 'TEXTSPLIT', category: 'Text', params: [p('text'), p('col_delimiter'), opt('row_delimiter'), opt('ignore_empty'), opt('match_mode'), opt('pad_with')], summary: 'Splits text across columns and/or rows using delimiters.' },
  { name: 'TEXTBEFORE', category: 'Text', params: [p('text'), p('delimiter'), opt('instance_num'), opt('match_mode'), opt('match_end'), opt('if_not_found')], summary: 'Returns text occurring before a given delimiter.' },
  { name: 'TEXTAFTER', category: 'Text', params: [p('text'), p('delimiter'), opt('instance_num'), opt('match_mode'), opt('match_end'), opt('if_not_found')], summary: 'Returns text occurring after a given delimiter.' },
  { name: 'EXACT', category: 'Text', params: [p('text1'), p('text2')], summary: 'Returns TRUE if two text strings are identically equal (case-sensitive).' },
  { name: 'CHAR', category: 'Text', params: [p('number')], summary: 'Returns the character for a code point (1–255).' },
  { name: 'CODE', category: 'Text', params: [p('text')], summary: 'Returns the numeric code for the first character in text.' },
  { name: 'UNICODE', category: 'Text', params: [p('text')], summary: 'Returns the Unicode code point of the first character in text.' },
  { name: 'UNICHAR', category: 'Text', params: [p('number')], summary: 'Returns the Unicode character for a given code point.' },
  { name: 'REGEXMATCH', category: 'Text', params: [p('text'), p('regular_expression')], summary: 'Returns TRUE if text matches a regular expression.' },
  { name: 'REGEXEXTRACT', category: 'Text', params: [p('text'), p('regular_expression')], summary: 'Extracts the first substring or capture group matching a regex.' },
  { name: 'REGEXREPLACE', category: 'Text', params: [p('text'), p('regular_expression'), p('replacement')], summary: 'Replaces substrings matching a regular expression.' },

  // --------------------------------------------------------------------- Math
  { name: 'ABS', category: 'Math', params: [p('number')], summary: 'Returns the absolute value of a number.' },
  { name: 'ROUND', category: 'Math', params: [p('number'), opt('num_digits')], summary: 'Rounds a number to a specified number of digits.' },
  { name: 'ROUNDUP', category: 'Math', params: [p('number'), opt('num_digits')], summary: 'Rounds a number away from zero to the specified digits.' },
  { name: 'ROUNDDOWN', category: 'Math', params: [p('number'), opt('num_digits')], summary: 'Rounds a number toward zero to the specified digits.' },
  { name: 'INT', category: 'Math', params: [p('number')], summary: 'Rounds a number down to the nearest integer.' },
  { name: 'TRUNC', category: 'Math', params: [p('number'), opt('num_digits')], summary: 'Truncates a number to an integer or specified decimal places.' },
  { name: 'MOD', category: 'Math', params: [p('number'), p('divisor')], summary: 'Returns the remainder after dividing number by divisor.' },
  { name: 'POWER', category: 'Math', params: [p('number'), p('power')], summary: 'Raises a number to a given power.' },
  { name: 'SQRT', category: 'Math', params: [p('number')], summary: 'Returns the positive square root of a number.' },
  { name: 'SIGN', category: 'Math', params: [p('number')], summary: 'Returns 1 for positive numbers, 0 for zero, and -1 for negative numbers.' },
  { name: 'CEILING', category: 'Math', params: [p('number'), p('significance')], summary: 'Rounds a number up to the nearest multiple of significance.' },
  { name: 'FLOOR', category: 'Math', params: [p('number'), p('significance')], summary: 'Rounds a number down to the nearest multiple of significance.' },
  { name: 'MROUND', category: 'Math', params: [p('number'), p('multiple')], summary: 'Rounds a number to the nearest specified multiple.' },
  { name: 'PI', category: 'Math', params: [], summary: 'Returns the mathematical constant pi (3.14159265358979).' },
  { name: 'EXP', category: 'Math', params: [p('number')], summary: 'Returns e raised to the power of number.' },
  { name: 'LN', category: 'Math', params: [p('number')], summary: 'Returns the natural logarithm of a positive number.' },
  { name: 'LOG', category: 'Math', params: [p('number'), opt('base')], summary: 'Returns the logarithm of a number to a specified base (default 10).' },
  { name: 'LOG10', category: 'Math', params: [p('number')], summary: 'Returns the base-10 logarithm of a positive number.' },
  { name: 'RAND', category: 'Math', params: [], summary: 'Returns a random decimal number between 0 (inclusive) and 1 (exclusive).' },
  { name: 'RANDBETWEEN', category: 'Math', params: [p('bottom'), p('top')], summary: 'Returns a random integer between bottom and top inclusive.' },
  { name: 'PRODUCT', category: 'Math', params: [p('number1'), opt('number2, ...')], summary: 'Multiplies all numeric arguments together.' },
  { name: 'QUOTIENT', category: 'Math', params: [p('numerator'), p('denominator')], summary: 'Returns the integer portion of a division.' },
  { name: 'GCD', category: 'Math', params: [p('number1'), opt('number2, ...')], summary: 'Returns the greatest common divisor of integers.' },
  { name: 'LCM', category: 'Math', params: [p('number1'), opt('number2, ...')], summary: 'Returns the least common multiple of integers.' },
  { name: 'FACT', category: 'Math', params: [p('number')], summary: 'Returns the factorial of a non-negative integer.' },
  { name: 'COMBIN', category: 'Math', params: [p('number'), p('number_chosen')], summary: 'Returns the number of combinations without repetition.' },
  { name: 'PERMUT', category: 'Math', params: [p('number'), p('number_chosen')], summary: 'Returns the number of permutations for a given selection.' },
  { name: 'SIN', category: 'Math', params: [p('number')], summary: 'Returns the sine of an angle given in radians.' },
  { name: 'COS', category: 'Math', params: [p('number')], summary: 'Returns the cosine of an angle given in radians.' },
  { name: 'TAN', category: 'Math', params: [p('number')], summary: 'Returns the tangent of an angle given in radians.' },
  { name: 'RADIANS', category: 'Math', params: [p('angle')], summary: 'Converts degrees to radians.' },
  { name: 'DEGREES', category: 'Math', params: [p('angle')], summary: 'Converts radians to degrees.' },

  // --------------------------------------------------------------- Statistics
  { name: 'MEDIAN', category: 'Statistics', params: [p('number1'), opt('number2, ...')], summary: 'Returns the median of the given numbers.' },
  { name: 'MODE', category: 'Statistics', params: [p('number1'), opt('number2, ...')], summary: 'Returns the most frequently occurring number (compatibility alias for MODE.SNGL).' },
  { name: 'MODE.SNGL', category: 'Statistics', params: [p('number1'), opt('number2, ...')], summary: 'Returns the single most frequently occurring number in a dataset.' },
  { name: 'STDEV', category: 'Statistics', params: [p('number1'), opt('number2, ...')], summary: 'Estimates sample standard deviation (compatibility alias for STDEV.S).' },
  { name: 'STDEV.S', category: 'Statistics', params: [p('number1'), opt('number2, ...')], summary: 'Calculates standard deviation based on a sample.' },
  { name: 'STDEVP', category: 'Statistics', params: [p('number1'), opt('number2, ...')], summary: 'Calculates population standard deviation (compatibility alias for STDEV.P).' },
  { name: 'STDEV.P', category: 'Statistics', params: [p('number1'), opt('number2, ...')], summary: 'Calculates standard deviation based on an entire population.' },
  { name: 'VAR', category: 'Statistics', params: [p('number1'), opt('number2, ...')], summary: 'Estimates sample variance (compatibility alias for VAR.S).' },
  { name: 'VAR.S', category: 'Statistics', params: [p('number1'), opt('number2, ...')], summary: 'Calculates variance based on a sample.' },
  { name: 'VARP', category: 'Statistics', params: [p('number1'), opt('number2, ...')], summary: 'Calculates population variance (compatibility alias for VAR.P).' },
  { name: 'VAR.P', category: 'Statistics', params: [p('number1'), opt('number2, ...')], summary: 'Calculates variance based on an entire population.' },
  { name: 'PERCENTILE', category: 'Statistics', params: [p('array'), p('k')], summary: 'Returns the k-th percentile inclusive (0 to 1).' },
  { name: 'PERCENTILE.INC', category: 'Statistics', params: [p('array'), p('k')], summary: 'Returns the k-th percentile of values in a range, inclusive (0 to 1).' },
  { name: 'PERCENTILE.EXC', category: 'Statistics', params: [p('array'), p('k')], summary: 'Returns the k-th percentile of values in a range, exclusive (0 < k < 1).' },
  { name: 'QUARTILE', category: 'Statistics', params: [p('array'), p('quart')], summary: 'Returns the quartile (0–4) of a dataset, inclusive.' },
  { name: 'QUARTILE.INC', category: 'Statistics', params: [p('array'), p('quart')], summary: 'Returns the quartile (0–4) of a dataset, inclusive.' },
  { name: 'QUARTILE.EXC', category: 'Statistics', params: [p('array'), p('quart')], summary: 'Returns the quartile (1–3) of a dataset, exclusive.' },
  { name: 'PERCENTRANK', category: 'Statistics', params: [p('array'), p('x'), opt('significance')], summary: 'Returns the percentage rank (0 to 1) of a value in a dataset.' },
  { name: 'PERCENTRANK.INC', category: 'Statistics', params: [p('array'), p('x'), opt('significance')], summary: 'Returns the inclusive percentage rank (0 to 1) of a value in a dataset.' },
  { name: 'RANK', category: 'Statistics', params: [p('number'), p('ref'), opt('order')], summary: 'Returns the rank of a number in a list (ties share top rank).' },
  { name: 'RANK.EQ', category: 'Statistics', params: [p('number'), p('ref'), opt('order')], summary: 'Returns the rank of a number in a list, assigning ties the top rank.' },
  { name: 'RANK.AVG', category: 'Statistics', params: [p('number'), p('ref'), opt('order')], summary: 'Returns the rank of a number in a list, assigning ties their average rank.' },
  { name: 'LARGE', category: 'Statistics', params: [p('array'), p('k')], summary: 'Returns the k-th largest value in a dataset.' },
  { name: 'SMALL', category: 'Statistics', params: [p('array'), p('k')], summary: 'Returns the k-th smallest value in a dataset.' },
  { name: 'CORREL', category: 'Statistics', params: [p('array1'), p('array2')], summary: 'Returns the Pearson correlation coefficient between two datasets.' },
  { name: 'RSQ', category: 'Statistics', params: [p('known_y'), p('known_x')], summary: 'Returns the square of the Pearson correlation coefficient (R²).' },
  { name: 'SLOPE', category: 'Statistics', params: [p('known_y'), p('known_x')], summary: 'Returns the slope of the linear regression line.' },
  { name: 'INTERCEPT', category: 'Statistics', params: [p('known_y'), p('known_x')], summary: 'Returns the y-intercept of the linear regression line.' },
  { name: 'FORECAST', category: 'Statistics', params: [p('x'), p('known_y'), p('known_x')], summary: 'Predicts a y value along a linear trend (compatibility alias for FORECAST.LINEAR).' },
  { name: 'FORECAST.LINEAR', category: 'Statistics', params: [p('x'), p('known_y'), p('known_x')], summary: 'Predicts a future value along a linear regression trend.' },
  { name: 'NORM.DIST', category: 'Statistics', params: [p('x'), p('mean'), p('standard_dev'), p('cumulative')], summary: 'Returns the normal distribution CDF or PDF for a given mean and standard deviation.' },
  { name: 'NORM.INV', category: 'Statistics', params: [p('probability'), p('mean'), p('standard_dev')], summary: 'Returns the inverse of the normal cumulative distribution.' },
  { name: 'NORM.S.DIST', category: 'Statistics', params: [p('z'), p('cumulative')], summary: 'Returns the standard normal distribution CDF or PDF.' },
  { name: 'NORM.S.INV', category: 'Statistics', params: [p('probability')], summary: 'Returns the inverse of the standard normal cumulative distribution.' },
  { name: 'T.DIST', category: 'Statistics', params: [p('x'), p('deg_freedom'), p('cumulative')], summary: 'Returns the left-tailed Student t-distribution CDF or PDF.' },
  { name: 'T.INV', category: 'Statistics', params: [p('probability'), p('deg_freedom')], summary: 'Returns the left-tailed inverse of the Student t-distribution.' },
  { name: 'CHISQ.DIST', category: 'Statistics', params: [p('x'), p('deg_freedom'), p('cumulative')], summary: 'Returns the left-tailed chi-squared distribution CDF or PDF.' },
  { name: 'CONFIDENCE.NORM', category: 'Statistics', params: [p('alpha'), p('standard_dev'), p('size')], summary: 'Returns the confidence interval half-width for a population mean using a normal distribution.' },

  // ---------------------------------------------------------------- Financial
  { name: 'PMT', category: 'Financial', params: [p('rate'), p('nper'), p('pv'), opt('fv'), opt('type')], summary: 'Calculates the periodic payment for an annuity with constant payments and interest rate.' },
  { name: 'IPMT', category: 'Financial', params: [p('rate'), p('per'), p('nper'), p('pv'), opt('fv'), opt('type')], summary: 'Returns the interest portion of an annuity payment for a given period.' },
  { name: 'PPMT', category: 'Financial', params: [p('rate'), p('per'), p('nper'), p('pv'), opt('fv'), opt('type')], summary: 'Returns the principal portion of an annuity payment for a given period.' },
  { name: 'PV', category: 'Financial', params: [p('rate'), p('nper'), p('pmt'), opt('fv'), opt('type')], summary: 'Returns the present value of a loan or investment.' },
  { name: 'FV', category: 'Financial', params: [p('rate'), p('nper'), p('pmt'), opt('pv'), opt('type')], summary: 'Returns the future value of an investment with periodic payments.' },
  { name: 'NPER', category: 'Financial', params: [p('rate'), p('pmt'), p('pv'), opt('fv'), opt('type')], summary: 'Returns the number of payment periods for an investment or loan.' },
  { name: 'RATE', category: 'Financial', params: [p('nper'), p('pmt'), p('pv'), opt('fv'), opt('type'), opt('guess')], summary: 'Returns the interest rate per period of an annuity.' },
  { name: 'NPV', category: 'Financial', params: [p('rate'), p('value1'), opt('value2, ...')], summary: 'Calculates net present value using a discount rate and periodic cash flows.' },
  { name: 'XNPV', category: 'Financial', params: [p('rate'), p('values'), p('dates')], summary: 'Calculates net present value for cash flows occurring on irregular dates.' },
  { name: 'IRR', category: 'Financial', params: [p('values'), opt('guess')], summary: 'Returns the internal rate of return for periodic cash flows.' },
  { name: 'XIRR', category: 'Financial', params: [p('values'), p('dates'), opt('guess')], summary: 'Returns the internal rate of return for cash flows on irregular dates.' },
  { name: 'MIRR', category: 'Financial', params: [p('values'), p('finance_rate'), p('reinvest_rate')], summary: 'Returns the modified internal rate of return for periodic cash flows.' },
  { name: 'SLN', category: 'Financial', params: [p('cost'), p('salvage'), p('life')], summary: 'Returns straight-line depreciation of an asset for one period.' },
  { name: 'DB', category: 'Financial', params: [p('cost'), p('salvage'), p('life'), p('period'), opt('month')], summary: 'Returns fixed-declining balance depreciation for a specified period.' },
  { name: 'DDB', category: 'Financial', params: [p('cost'), p('salvage'), p('life'), p('period'), opt('factor')], summary: 'Returns double-declining (or custom factor) balance depreciation.' },
  { name: 'EFFECT', category: 'Financial', params: [p('nominal_rate'), p('npery')], summary: 'Returns the effective annual interest rate given nominal rate and compounding periods.' },
  { name: 'NOMINAL', category: 'Financial', params: [p('effect_rate'), p('npery')], summary: 'Returns the nominal annual interest rate given effective rate and compounding periods.' },

  // ------------------------------------------------------------ Dynamic Array
  { name: 'FILTER', category: 'Dynamic Array', params: [p('array'), p('include'), opt('if_empty')], summary: 'Filters rows or columns of an array based on a boolean condition.' },
  { name: 'SORT', category: 'Dynamic Array', params: [p('array'), opt('sort_index'), opt('sort_order'), opt('by_col')], summary: 'Sorts the contents of a range or array.' },
  { name: 'SORTBY', category: 'Dynamic Array', params: [p('array'), p('by_array1'), opt('sort_order1'), opt('by_array2, sort_order2, ...')], summary: 'Sorts a range or array by the values in one or more corresponding ranges.' },
  { name: 'UNIQUE', category: 'Dynamic Array', params: [p('array'), opt('by_col'), opt('exactly_once')], summary: 'Returns unique rows or values from a range or array.' },
  { name: 'SEQUENCE', category: 'Dynamic Array', params: [p('rows'), opt('columns'), opt('start'), opt('step')], summary: 'Generates a sequential array of numbers.' },
  { name: 'TOCOL', category: 'Dynamic Array', params: [p('array'), opt('ignore'), opt('scan_by_column')], summary: 'Flattens a 2D array into a single column.' },
  { name: 'TOROW', category: 'Dynamic Array', params: [p('array'), opt('ignore'), opt('scan_by_column')], summary: 'Flattens a 2D array into a single row.' },
  { name: 'VSTACK', category: 'Dynamic Array', params: [p('array1'), opt('array2, ...')], summary: 'Stacks arrays vertically into one combined array.' },
  { name: 'HSTACK', category: 'Dynamic Array', params: [p('array1'), opt('array2, ...')], summary: 'Stacks arrays horizontally into one combined array.' },
  { name: 'TAKE', category: 'Dynamic Array', params: [p('array'), p('rows'), opt('columns')], summary: 'Returns the first or last specified rows and columns from an array.' },
  { name: 'DROP', category: 'Dynamic Array', params: [p('array'), p('rows'), opt('columns')], summary: 'Drops the first or last specified rows and columns from an array.' },
  { name: 'CHOOSECOLS', category: 'Dynamic Array', params: [p('array'), p('col_num1'), opt('col_num2, ...')], summary: 'Returns the specified columns from an array.' },
  { name: 'CHOOSEROWS', category: 'Dynamic Array', params: [p('array'), p('row_num1'), opt('row_num2, ...')], summary: 'Returns the specified rows from an array.' },
  { name: 'TRANSPOSE', category: 'Dynamic Array', params: [p('array')], summary: 'Swaps rows and columns of a range or array.' },
  { name: 'FREQUENCY', category: 'Dynamic Array', params: [p('data_array'), p('bins_array')], summary: 'Calculates a vertical frequency distribution across bin thresholds.' },

  // ------------------------------------------------------------------- Lambda
  { name: 'LET', category: 'Lambda', params: [p('name1'), p('name_value1'), opt('name2, name_value2, ...'), p('calculation')], summary: 'Assigns names to intermediate results for reuse within a calculation.' },
  { name: 'LAMBDA', category: 'Lambda', params: [opt('parameter1, ...'), p('calculation')], summary: 'Creates a reusable custom function with parameters and a calculation.' },
  { name: 'ISOMITTED', category: 'Lambda', params: [p('argument')], summary: 'Checks whether an optional LAMBDA parameter was omitted.' },
  { name: 'MAP', category: 'Lambda', params: [p('array1'), opt('array2, ...'), p('lambda')], summary: 'Applies a LAMBDA to each element of one or more arrays.' },
  { name: 'REDUCE', category: 'Lambda', params: [opt('initial_value'), p('array'), p('lambda')], summary: 'Reduces an array to a single accumulated value using a LAMBDA.' },
  { name: 'SCAN', category: 'Lambda', params: [opt('initial_value'), p('array'), p('lambda')], summary: 'Scans an array with a LAMBDA, returning every intermediate accumulated value.' },
  { name: 'BYROW', category: 'Lambda', params: [p('array'), p('lambda')], summary: 'Applies a LAMBDA to each row of an array and returns one result per row.' },
  { name: 'BYCOL', category: 'Lambda', params: [p('array'), p('lambda')], summary: 'Applies a LAMBDA to each column of an array and returns one result per column.' },
  { name: 'MAKEARRAY', category: 'Lambda', params: [p('rows'), p('cols'), p('lambda')], summary: 'Creates an array of the given dimensions by calling LAMBDA(row, col).' },

  // ---------------------------------------------------------------- Sparkline
  { name: 'SPARKLINE', category: 'Sparkline', params: [p('data'), opt('kind'), opt('min'), opt('max')], summary: 'Draws an inline chart ("line", "column", "bar", or "winloss") for up to 256 cells.' },

  // ------------------------------------------------------------------- Script
  { name: 'GO', category: 'Script', params: [p('code'), opt('arg1, ...')], summary: 'Runs a sandboxed Go expression or block and returns a scalar or dynamic array.' },
  { name: 'PYTHON', category: 'Script', params: [p('code'), opt('arg1, ...')], summary: 'Runs a Python expression or script in Edzet’s managed runtime and returns a scalar or dynamic array.' },
  { name: 'PY', category: 'Script', params: [p('code'), opt('arg1, ...')], summary: 'Alias for PYTHON; runs Python code in Edzet’s managed runtime.' },
  { name: 'R', category: 'Script', params: [p('code'), opt('arg1, ...')], summary: 'Runs an R expression or script in Edzet’s managed runtime and returns a scalar or dynamic array.' },
]

export const FORMULA_CATALOG_BY_NAME: ReadonlyMap<string, FormulaEntry> = new Map(
  FORMULA_CATALOG.map(entry => [entry.name, entry]),
)

const SORTED_CATALOG: readonly FormulaEntry[] = [...FORMULA_CATALOG].sort((a, b) => a.name.localeCompare(b.name))

export function lookupFormulaEntry(name: string): FormulaEntry | undefined {
  return FORMULA_CATALOG_BY_NAME.get(normalizeFunctionName(name))
}

export function formatParam(param: FormulaParam): string {
  return param.optional ? `[${param.name}]` : param.name
}

export function formatSignature(entry: FormulaEntry): string {
  return `${entry.name}(${entry.params.map(formatParam).join(', ')})`
}

const IDENT_START = /[A-Za-z_]/
const IDENT_CHAR = /[A-Za-z0-9_.]/
const HAS_LETTER = /[A-Za-z]/
const CELL_REF_SHAPE = /^[A-Z]{1,3}\d+$/
const ALLOWED_BEFORE_FN = new Set(['=', '(', ',', ';', '{', '+', '-', '*', '/', '^', '&', '<', '>'])

type StackFrame =
  | { kind: 'call'; fnName: string; paramIndex: number }
  | { kind: 'paren' }
  | { kind: 'brace' }

/**
 * Parses formula text up to `cursor` (respecting string literals, quoted sheet
 * names, array braces, nested parentheses, and `,`/`;` separators) to return
 * live autocomplete matches and active function signature context.
 */
export function getFormulaContext(input: string, cursor: number): FormulaContext {
  const pos = Math.max(0, Math.min(cursor, input.length))
  if (pos <= 0 || !input.startsWith('=')) {
    return { autocomplete: null, signature: null }
  }

  const stack: StackFrame[] = []
  let inString = false
  let inSheetQuote = false
  let lastIdent: string | null = null
  let lastIdentPrecededByBang = false
  let lastNonSpace = '='

  let i = 1
  while (i < pos) {
    const ch = input[i]
    if (inString) {
      if (ch === '"') {
        if (i + 1 < pos && input[i + 1] === '"') {
          i += 2
          continue
        }
        inString = false
        lastNonSpace = '"'
      }
      i++
      continue
    }
    if (inSheetQuote) {
      if (ch === "'") {
        if (i + 1 < pos && input[i + 1] === "'") {
          i += 2
          continue
        }
        inSheetQuote = false
        lastNonSpace = "'"
      }
      i++
      continue
    }

    if (ch === '"') {
      inString = true
      lastIdent = null
      i++
      continue
    }
    if (ch === "'") {
      inSheetQuote = true
      lastIdent = null
      i++
      continue
    }
    if (ch === ' ' || ch === '\t' || ch === '\n' || ch === '\r') {
      i++
      continue
    }

    if (IDENT_START.test(ch)) {
      const start = i
      while (i < pos && IDENT_CHAR.test(input[i])) i++
      lastIdent = input.slice(start, i)
      lastIdentPrecededByBang = lastNonSpace === '!' || lastNonSpace === ':' || lastNonSpace === '$' || lastNonSpace === '#'
      lastNonSpace = input[i - 1]
      continue
    }

    if (ch === '(') {
      if (lastIdent && !lastIdentPrecededByBang) {
        stack.push({ kind: 'call', fnName: lastIdent, paramIndex: 0 })
      } else {
        stack.push({ kind: 'paren' })
      }
      lastIdent = null
      lastNonSpace = '('
      i++
      continue
    }

    if (ch === ')') {
      if (stack.length > 0 && stack[stack.length - 1].kind !== 'brace') {
        stack.pop()
      }
      lastIdent = null
      lastNonSpace = ')'
      i++
      continue
    }

    if (ch === '{') {
      stack.push({ kind: 'brace' })
      lastIdent = null
      lastNonSpace = '{'
      i++
      continue
    }

    if (ch === '}') {
      if (stack.length > 0 && stack[stack.length - 1].kind === 'brace') {
        stack.pop()
      }
      lastIdent = null
      lastNonSpace = '}'
      i++
      continue
    }

    if (ch === ',' || ch === ';') {
      if (stack.length > 0) {
        const top = stack[stack.length - 1]
        if (top.kind === 'call') top.paramIndex++
      }
      lastIdent = null
      lastNonSpace = ch
      i++
      continue
    }

    lastIdent = null
    lastNonSpace = ch
    i++
  }

  // Find innermost open function call for signature help.
  let signature: SignatureContext | null = null
  for (let s = stack.length - 1; s >= 0; s--) {
    const frame = stack[s]
    if (frame.kind === 'call') {
      const entry = lookupFormulaEntry(frame.fnName)
      if (entry) {
        signature = { entry, activeParamIndex: frame.paramIndex }
      }
      break
    }
  }

  // No autocomplete inside string literals or quoted sheet names.
  if (inString || inSheetQuote) {
    return { autocomplete: null, signature }
  }

  // Find active identifier token touching `pos`.
  let tokenStart = pos
  while (tokenStart > 1 && IDENT_CHAR.test(input[tokenStart - 1])) {
    tokenStart--
  }
  let tokenEnd = pos
  while (tokenEnd < input.length && IDENT_CHAR.test(input[tokenEnd])) {
    tokenEnd++
  }

  const rawPrefix = input.slice(tokenStart, pos)
  if (!rawPrefix || !IDENT_START.test(rawPrefix[0]) || !HAS_LETTER.test(rawPrefix)) {
    return { autocomplete: null, signature }
  }

  // Verify the character before `tokenStart` (ignoring spaces) can start a function call.
  let prev = tokenStart - 1
  while (prev > 0 && (input[prev] === ' ' || input[prev] === '\t' || input[prev] === '\n' || input[prev] === '\r')) {
    prev--
  }
  const prevChar = prev >= 0 ? input[prev] : ''
  if (!ALLOWED_BEFORE_FN.has(prevChar)) {
    return { autocomplete: null, signature }
  }

  const normalizedPrefix = normalizeFunctionName(rawPrefix)
  if (!normalizedPrefix || !HAS_LETTER.test(normalizedPrefix)) {
    return { autocomplete: null, signature }
  }

  const prefixMatches: FormulaEntry[] = []
  const substringMatches: FormulaEntry[] = []
  const allowSubstring = normalizedPrefix.length >= 2 && !CELL_REF_SHAPE.test(normalizedPrefix)

  for (const entry of SORTED_CATALOG) {
    if (entry.name.startsWith(normalizedPrefix)) {
      prefixMatches.push(entry)
    } else if (allowSubstring && entry.name.includes(normalizedPrefix)) {
      substringMatches.push(entry)
    }
  }

  const matches = prefixMatches.length || substringMatches.length
    ? [...prefixMatches, ...substringMatches]
    : []

  const autocomplete: AutocompleteContext | null = matches.length
    ? { prefix: rawPrefix, tokenStart, tokenEnd, matches }
    : null

  return { autocomplete, signature }
}

/**
 * Replaces the active function-name token at `cursor` with `FNNAME(` while
 * preserving trailing text (and reusing an already-present `(` when editing
 * an existing function call name).
 */
export function applyAutocomplete(
  input: string,
  cursor: number,
  fnName: string,
): { value: string; cursor: number } {
  const pos = Math.max(0, Math.min(cursor, input.length))
  const canonical = normalizeFunctionName(fnName)
  const ctx = getFormulaContext(input, pos)

  const start = ctx.autocomplete ? ctx.autocomplete.tokenStart : pos
  const end = ctx.autocomplete ? ctx.autocomplete.tokenEnd : pos

  const before = input.slice(0, start)
  const after = input.slice(end)
  const hasParen = after.startsWith('(')
  const insert = hasParen ? canonical : `${canonical}(`
  const value = before + insert + after
  const nextCursor = start + canonical.length + 1
  return { value, cursor: nextCursor }
}
