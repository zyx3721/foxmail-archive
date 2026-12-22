import { VAULT_ACTION_LABEL } from './ui';

export const EVENT_EXPORT_FIELDS = [
  { id: 'time', label: '时间' },
  { id: 'action', label: '操作' },
  { id: 'dir', label: '目录' },
  { id: 'mailbox', label: '邮箱' },
  { id: 'new_dir', label: '新目录' },
  { id: 'mails', label: '邮件数' },
  { id: 'result', label: '结果' },
  { id: 'note', label: '备注' },
  { id: 'error', label: '错误' },
] as const;

export type EventExportFieldId = (typeof EVENT_EXPORT_FIELDS)[number]['id'];

export const EVENT_EXPORT_FORMATS = [
  { id: 'xlsx', label: 'XLSX' },
  { id: 'xls', label: 'XLS' },
  { id: 'csv', label: 'CSV' },
  { id: 'txt', label: 'TXT' },
] as const;

export type EventExportFormat = (typeof EVENT_EXPORT_FORMATS)[number]['id'];

type EventRow = Record<string, unknown>;

function fieldText(value: unknown): string {
  if (value === undefined || value === null || value === '') return '-';
  return String(value);
}

function eventFieldValue(ev: EventRow, id: EventExportFieldId): string {
  switch (id) {
    case 'time':
      return fieldText(ev.time);
    case 'action': {
      const action = String(ev.action || '');
      return VAULT_ACTION_LABEL[action] || action || '-';
    }
    case 'dir':
      return fieldText(ev.dir);
    case 'mailbox':
      return fieldText(ev.mailbox);
    case 'new_dir':
      return fieldText(ev.new_dir);
    case 'mails':
      return fieldText(ev.mails);
    case 'result':
      return fieldText(ev.result);
    case 'note':
      return fieldText(ev.note);
    case 'error':
      return fieldText(ev.error);
  }
}

export function buildEventExportMatrix(
  events: EventRow[],
  fields: EventExportFieldId[]
): string[][] {
  const headers = fields.map(id => EVENT_EXPORT_FIELDS.find(field => field.id === id)?.label ?? id);
  return [headers, ...events.map(ev => fields.map(id => eventFieldValue(ev, id)))];
}

export function sanitizeExportName(value: string): string {
  const printable = Array.from(value)
    .filter(char => (char.codePointAt(0) ?? 0) >= 32)
    .join('');
  const cleaned = printable
    .trim()
    .replace(/[<>:"/\\|?*]+/g, '-')
    .replace(/\s+/g, '-');
  return cleaned || `操作记录-${Date.now()}`;
}

function safeText(value: unknown): string {
  const text = String(value ?? '')
    .replace(/\s+/g, ' ')
    .trim();
  return /^[=+\-@]/.test(text) && text.length > 1 ? `'${text}` : text;
}

function quoteCsv(value: unknown): string {
  const text = safeText(value);
  return !/[",\r\n]/.test(text) ? text : `"${text.replace(/"/g, '""')}"`;
}

function toCsv(matrix: string[][]): string {
  return `\uFEFF${matrix.map(row => row.map(quoteCsv).join(',')).join('\r\n')}`;
}

function displayWidth(value: string): number {
  return Array.from(value).reduce(
    (width, char) => width + ((char.codePointAt(0) ?? 0) > 0xff ? 2 : 1),
    0
  );
}

function columnWidths(matrix: unknown[][]): number[] {
  const columnCount = matrix.reduce((max, row) => Math.max(max, row.length), 0);
  return Array.from({ length: columnCount }, (_, index) =>
    Math.min(72, Math.max(6, ...matrix.map(row => displayWidth(safeText(row[index] ?? '')) + 2)))
  );
}

function toFixedWidth(matrix: string[][]): string {
  if (matrix.length === 0) return '\uFEFF';
  const widths = columnWidths(matrix).map(width => Math.ceil((width + 4) / 8) * 8);
  const starts = widths.map((_, index) =>
    widths.slice(0, index).reduce((total, item) => total + item, 0)
  );
  const lines = matrix.map(row => {
    let output = '';
    let position = 0;
    row.forEach((value, index) => {
      const target = starts[index] ?? position;
      if (position < target) output += ' '.repeat(target - position);
      const text = safeText(value);
      output += text;
      position = target + displayWidth(text);
    });
    return output.trimEnd();
  });
  return `\uFEFF${lines.join('\r\n')}`;
}

function escapeHtml(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

function toExcelHtml(matrix: string[][]): string {
  const widths = columnWidths(matrix);
  const rows = matrix
    .map(
      (row, index) =>
        `<tr>${row
          .map(value => {
            const text = escapeHtml(safeText(value));
            return index === 0 ? `<th>${text}</th>` : `<td>${text}</td>`;
          })
          .join('')}</tr>`
    )
    .join('');
  return `\uFEFF<!doctype html><html xmlns:o="urn:schemas-microsoft-com:office" xmlns:x="urn:schemas-microsoft-com:office:excel"><head><meta charset="utf-8"><style>table{border-collapse:collapse}col{mso-width-source:userset}td,th{border:1px solid #d9e2ec;padding:4px 8px;text-align:center;vertical-align:middle;background-color:transparent;font-family:"宋体",SimSun,serif;white-space:nowrap}th{font-weight:700;mso-number-format:"\\@"}td{mso-number-format:"\\@"}</style></head><body><table><colgroup>${widths.map(width => `<col style="width:${Math.round(width * 11 + 34)}px">`).join('')}</colgroup>${rows}</table></body></html>`;
}

function escapeXml(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

function cellRef(rowIndex: number, columnIndex: number): string {
  let column = '';
  for (let value = columnIndex + 1; value > 0; value = Math.floor((value - 1) / 26)) {
    column = String.fromCharCode(65 + ((value - 1) % 26)) + column;
  }
  return `${column}${rowIndex + 1}`;
}

type ExportCellValue = { kind: 'text'; text: string } | { kind: 'number'; value: number };

const numericPattern = /^-?(0|[1-9]\d*)(\.\d+)?$/;
const maxNumericLength = 15;

function parseExportCell(value: unknown): ExportCellValue {
  if (typeof value === 'number') {
    return Number.isFinite(value) ? { kind: 'number', value } : { kind: 'text', text: '' };
  }
  if (typeof value === 'string') {
    const text = value.replace(/\s+/g, ' ').trim();
    if (text.length > 0 && text.length <= maxNumericLength && numericPattern.test(text)) {
      return { kind: 'number', value: Number(text) };
    }
  }
  return { kind: 'text', text: safeText(value) };
}

const stylesXml =
  '<?xml version="1.0" encoding="UTF-8"?><styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><fonts count="2"><font><sz val="11"/><name val="宋体"/><family val="3"/><charset val="134"/></font><font><b/><sz val="11"/><name val="宋体"/><family val="3"/><charset val="134"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="2"><border><left/><right/><top/><bottom/></border><border><left style="thin"><color rgb="FFD9E2EC"/></left><right style="thin"><color rgb="FFD9E2EC"/></right><top style="thin"><color rgb="FFD9E2EC"/></top><bottom style="thin"><color rgb="FFD9E2EC"/></bottom></border></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="5"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="49" fontId="0" fillId="0" borderId="1" xfId="0" applyAlignment="1" applyBorder="1" applyNumberFormat="1"><alignment horizontal="center" vertical="center"/></xf><xf numFmtId="49" fontId="1" fillId="0" borderId="1" xfId="0" applyAlignment="1" applyBorder="1" applyFont="1" applyNumberFormat="1"><alignment horizontal="center" vertical="center"/></xf><xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyAlignment="1" applyBorder="1" applyNumberFormat="1"><alignment horizontal="center" vertical="center"/></xf><xf numFmtId="49" fontId="0" fillId="0" borderId="1" xfId="0" applyAlignment="1" applyBorder="1" applyNumberFormat="1"><alignment horizontal="center" vertical="center" wrapText="1"/></xf></cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>';

function buildStyledXlsx(matrix: unknown[][]): Uint8Array {
  const columns = columnWidths(matrix)
    .map(
      (width, index) =>
        `<col min="${index + 1}" max="${index + 1}" width="${Math.min(Math.max(width + 2, 9), 80)}" customWidth="1"/>`
    )
    .join('');
  const sheetRows = matrix
    .map(
      (row, rowIndex) =>
        `<row r="${rowIndex + 1}">${row
          .map((value, columnIndex) => {
            const ref = cellRef(rowIndex, columnIndex);
            if (rowIndex === 0) {
              return `<c r="${ref}" t="inlineStr" s="2"><is><t>${escapeXml(safeText(value))}</t></is></c>`;
            }
            if (typeof value === 'string' && value.includes('\n')) {
              const escaped = escapeXml(value).replace(/\n/g, '&#10;');
              return `<c r="${ref}" t="inlineStr" s="4"><is><t xml:space="preserve">${escaped}</t></is></c>`;
            }
            const cell = parseExportCell(value);
            if (cell.kind === 'number') {
              return `<c r="${ref}" s="3"><v>${cell.value}</v></c>`;
            }
            return `<c r="${ref}" t="inlineStr" s="1"><is><t>${escapeXml(cell.text)}</t></is></c>`;
          })
          .join('')}</row>`
    )
    .join('');

  const files = new Map<string, string>([
    [
      '[Content_Types].xml',
      '<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/></Types>',
    ],
    [
      '_rels/.rels',
      '<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>',
    ],
    [
      'xl/workbook.xml',
      '<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="操作记录" sheetId="1" r:id="rId1"/></sheets></workbook>',
    ],
    [
      'xl/_rels/workbook.xml.rels',
      '<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>',
    ],
    ['xl/styles.xml', stylesXml],
    [
      'xl/worksheets/sheet1.xml',
      `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><cols>${columns}</cols><sheetData>${sheetRows}</sheetData></worksheet>`,
    ],
  ]);
  return zipFiles(files);
}

function zipFiles(files: Map<string, string>): Uint8Array {
  const encoder = new TextEncoder();
  const chunks: Uint8Array[] = [];
  const central: Uint8Array[] = [];
  let offset = 0;
  for (const [name, content] of files) {
    const nameBytes = encoder.encode(name);
    const data = encoder.encode(content);
    const checksum = crc32(data);
    const local = concat(
      u32(0x04034b50),
      u16(20),
      u16(0x800),
      u16(0),
      u16(0),
      u16(0),
      u32(checksum),
      u32(data.length),
      u32(data.length),
      u16(nameBytes.length),
      u16(0),
      nameBytes,
      data
    );
    chunks.push(local);
    central.push(
      concat(
        u32(0x02014b50),
        u16(20),
        u16(20),
        u16(0x800),
        u16(0),
        u16(0),
        u16(0),
        u32(checksum),
        u32(data.length),
        u32(data.length),
        u16(nameBytes.length),
        u16(0),
        u16(0),
        u16(0),
        u16(0),
        u32(0),
        u32(offset),
        nameBytes
      )
    );
    offset += local.length;
  }
  const centralSize = central.reduce((total, chunk) => total + chunk.length, 0);
  return concat(
    ...chunks,
    ...central,
    u32(0x06054b50),
    u16(0),
    u16(0),
    u16(files.size),
    u16(files.size),
    u32(centralSize),
    u32(offset),
    u16(0)
  );
}

function concat(...parts: Uint8Array[]): Uint8Array {
  const output = new Uint8Array(parts.reduce((total, part) => total + part.length, 0));
  let offset = 0;
  for (const part of parts) {
    output.set(part, offset);
    offset += part.length;
  }
  return output;
}

function u16(value: number): Uint8Array {
  const bytes = new Uint8Array(2);
  new DataView(bytes.buffer).setUint16(0, value, true);
  return bytes;
}

function u32(value: number): Uint8Array {
  const bytes = new Uint8Array(4);
  new DataView(bytes.buffer).setUint32(0, value >>> 0, true);
  return bytes;
}

const crcTable = new Uint32Array(256).map((_, index) => {
  let value = index;
  for (let bit = 0; bit < 8; bit += 1) {
    value = value & 1 ? 0xedb88320 ^ (value >>> 1) : value >>> 1;
  }
  return value >>> 0;
});

function crc32(data: Uint8Array): number {
  let crc = 0xffffffff;
  for (const value of data) crc = crcTable[(crc ^ value) & 0xff] ^ (crc >>> 8);
  return (crc ^ 0xffffffff) >>> 0;
}

export function buildEventExportFile(
  events: EventRow[],
  fields: EventExportFieldId[],
  format: EventExportFormat
): { blob: Blob; extension: EventExportFormat } {
  const matrix = buildEventExportMatrix(events, fields);
  if (format === 'csv') {
    return {
      blob: new Blob([toCsv(matrix)], { type: 'text/csv; charset=utf-8' }),
      extension: format,
    };
  }
  if (format === 'txt') {
    return {
      blob: new Blob([toFixedWidth(matrix)], { type: 'text/plain; charset=utf-8' }),
      extension: format,
    };
  }
  if (format === 'xls') {
    return {
      blob: new Blob([toExcelHtml(matrix)], { type: 'application/vnd.ms-excel; charset=utf-8' }),
      extension: format,
    };
  }
  const bytes = buildStyledXlsx(matrix);
  return {
    blob: new Blob([bytes as unknown as BlobPart], {
      type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    }),
    extension: format,
  };
}
