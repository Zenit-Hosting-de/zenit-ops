import { HttpErrorResponse } from '@angular/common/http';
import { describe, expect, it } from 'vitest';
import { extractError } from './error.util';

describe('extractError', () => {
  it('returns trimmed plain string errors', () => {
    expect(extractError('  Verbindung fehlgeschlagen  ')).toBe('Verbindung fehlgeschlagen');
    expect(extractError('Timeout')).toBe('Timeout');
  });

  it('returns fallback for empty or whitespace-only strings', () => {
    expect(extractError('')).toBe('Unbekannter Fehler');
    expect(extractError('   \n\t  ')).toBe('Unbekannter Fehler');
    expect(extractError('   ', 'Eigener Fallback')).toBe('Eigener Fallback');
  });

  it('extracts trimmed string body from HttpErrorResponse', () => {
    const err = new HttpErrorResponse({
      error: '  Ungültige Anfrage  ',
      status: 400,
      statusText: 'Bad Request',
      url: '/api/items',
    });

    expect(extractError(err)).toBe('Ungültige Anfrage');
  });

  it('extracts nested error.error string from HttpErrorResponse body', () => {
    const err = new HttpErrorResponse({
      error: { error: '  Konflikt beim Speichern  ', message: 'Fallback-Nachricht' },
      status: 409,
      statusText: 'Conflict',
      url: '/api/items',
    });

    expect(extractError(err)).toBe('Konflikt beim Speichern');
  });

  it('extracts nested error.message when error.error is absent or blank', () => {
    const missingNestedErr = new HttpErrorResponse({
      error: { message: '  Token abgelaufen  ' },
      status: 401,
      statusText: 'Unauthorized',
      url: '/api/auth',
    });
    const blankNestedErr = new HttpErrorResponse({
      error: { error: '   ', message: '  Nicht autorisiert  ' },
      status: 403,
      statusText: 'Forbidden',
      url: '/api/auth',
    });

    expect(extractError(missingNestedErr)).toBe('Token abgelaufen');
    expect(extractError(blankNestedErr)).toBe('Nicht autorisiert');
  });

  it('falls back to HttpErrorResponse.message when body has no usable text', () => {
    const emptyBodyErr = new HttpErrorResponse({
      error: null,
      status: 502,
      statusText: 'Bad Gateway',
      url: '/api/health',
    });
    const whitespaceBodyErr = new HttpErrorResponse({
      error: '   ',
      status: 500,
      statusText: 'Internal Server Error',
      url: '/api/run',
    });
    const nonStringNestedErr = new HttpErrorResponse({
      error: { error: 123, message: false },
      status: 503,
      statusText: 'Service Unavailable',
      url: '/api/status',
    });

    expect(extractError(emptyBodyErr)).toBe('Http failure response for /api/health: 502 Bad Gateway');
    expect(extractError(whitespaceBodyErr)).toBe(
      'Http failure response for /api/run: 500 Internal Server Error',
    );
    expect(extractError(nonStringNestedErr)).toBe(
      'Http failure response for /api/status: 503 Service Unavailable',
    );
  });

  it('extracts trimmed message from Error instances and plain objects', () => {
    expect(extractError(new Error('  Disk full  '))).toBe('Disk full');
    expect(extractError({ message: '  API offline  ' })).toBe('API offline');
    expect(extractError({ error: { error: '  nested  ' } })).toBe('nested');
    expect(extractError({ error: { error: '   ', message: '  ' }, message: '  outer  ' })).toBe(
      'outer',
    );
  });

  it('returns fallback when Error or object fields are blank or non-string', () => {
    expect(extractError(new Error(''))).toBe('Unbekannter Fehler');
    expect(extractError(new Error('   '))).toBe('Unbekannter Fehler');
    expect(extractError({ error: { error: 42, message: null } }, 'Custom')).toBe('Custom');
    expect(extractError({ error: '   ', message: '   ' }, 'Custom')).toBe('Custom');
    expect(extractError({ status: 500 })).toBe('Unbekannter Fehler');
    expect(extractError({})).toBe('Unbekannter Fehler');
  });

  it('returns fallback for null, undefined, numbers, booleans, symbols, and arrays', () => {
    expect(extractError(null)).toBe('Unbekannter Fehler');
    expect(extractError(undefined)).toBe('Unbekannter Fehler');
    expect(extractError(0)).toBe('Unbekannter Fehler');
    expect(extractError(42, 'Zahl')).toBe('Zahl');
    expect(extractError(Number.NaN, 'NaN-Fallback')).toBe('NaN-Fallback');
    expect(extractError(true, 'Bool')).toBe('Bool');
    expect(extractError(false, 'Bool')).toBe('Bool');
    expect(extractError(Symbol('err'), 'Symbol')).toBe('Symbol');
    expect(extractError(['msg'], 'Array')).toBe('Array');
  });
});
