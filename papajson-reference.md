Full PapaJSON Tools source — shared by Erald as reference for building sudo admin table viewer features.

Notable patterns:
- Client-side sortable tables with sort indicators (asc/desc)
- Real-time text search across all columns
- Query builder with AND/OR groups, field selectors, operators per type
- JSON tree viewer with expand/collapse
- JSON differ (original vs new)
- CSV parsing with quote handling
- Excel upload (XLSX) and download
- API client with auth types (basic, OAuth2, API key), custom headers, params
- Google Sheets import via CSV export + CORS proxy
- URL fetch
- localStorage config save/load/delete for all sources
- JSON structure interpreter with type detection (integer, float, date, datetime, string)
