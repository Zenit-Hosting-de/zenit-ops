import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { copyToClipboard } from './clipboard.util';

describe('copyToClipboard', () => {
  let originalClipboard: PropertyDescriptor | undefined;
  let originalExecCommand: PropertyDescriptor | undefined;

  beforeEach(() => {
    originalClipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
    originalExecCommand = Object.getOwnPropertyDescriptor(document, 'execCommand');
  });

  afterEach(() => {
    if (originalClipboard) {
      Object.defineProperty(navigator, 'clipboard', originalClipboard);
    } else {
      Object.defineProperty(navigator, 'clipboard', {
        value: undefined,
        configurable: true,
      });
    }

    if (originalExecCommand) {
      Object.defineProperty(document, 'execCommand', originalExecCommand);
    } else {
      Reflect.deleteProperty(document, 'execCommand');
    }

    vi.restoreAllMocks();
    document.body.innerHTML = '';
  });

  function setClipboard(value: { writeText?: (text: string) => Promise<void> } | undefined): void {
    Object.defineProperty(navigator, 'clipboard', {
      value,
      configurable: true,
    });
  }

  function setExecCommand(fn: ((commandId: string) => boolean) | undefined): void {
    Object.defineProperty(document, 'execCommand', {
      value: fn,
      configurable: true,
      writable: true,
    });
  }

  it('uses navigator.clipboard.writeText when available and succeeds', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    const execCommand = vi.fn().mockReturnValue(true);
    setClipboard({ writeText });
    setExecCommand(execCommand);

    const result = await copyToClipboard('hello world');

    expect(result).toBe(true);
    expect(writeText).toHaveBeenCalledTimes(1);
    expect(writeText).toHaveBeenCalledWith('hello world');
    expect(execCommand).not.toHaveBeenCalled();
    expect(document.querySelectorAll('textarea').length).toBe(0);
  });

  it('falls back to execCommand when navigator.clipboard.writeText rejects', async () => {
    const writeText = vi.fn().mockRejectedValue(new Error('Permission denied'));
    let capturedValue = '';
    const execCommand = vi.fn((commandId: string) => {
      const textarea = document.body.querySelector('textarea');
      capturedValue = textarea ? textarea.value : '';
      return commandId === 'copy';
    });
    setClipboard({ writeText });
    setExecCommand(execCommand);

    const result = await copyToClipboard('fallback text');

    expect(result).toBe(true);
    expect(writeText).toHaveBeenCalledWith('fallback text');
    expect(execCommand).toHaveBeenCalledTimes(1);
    expect(execCommand).toHaveBeenCalledWith('copy');
    expect(capturedValue).toBe('fallback text');
    expect(document.querySelectorAll('textarea').length).toBe(0);
  });

  it('falls back to execCommand when navigator.clipboard is unavailable', async () => {
    let capturedValue = '';
    const execCommand = vi.fn((commandId: string) => {
      const textarea = document.body.querySelector('textarea');
      capturedValue = textarea ? textarea.value : '';
      return commandId === 'copy';
    });
    setClipboard(undefined);
    setExecCommand(execCommand);

    const result = await copyToClipboard('lan http copy');

    expect(result).toBe(true);
    expect(execCommand).toHaveBeenCalledTimes(1);
    expect(execCommand).toHaveBeenCalledWith('copy');
    expect(capturedValue).toBe('lan http copy');
    expect(document.querySelectorAll('textarea').length).toBe(0);
  });

  it('returns false and cleans up when Clipboard API rejects and execCommand returns false', async () => {
    const writeText = vi.fn().mockRejectedValue(new Error('NotAllowedError'));
    const execCommand = vi.fn().mockReturnValue(false);
    setClipboard({ writeText });
    setExecCommand(execCommand);

    const result = await copyToClipboard('cannot copy');

    expect(result).toBe(false);
    expect(writeText).toHaveBeenCalledWith('cannot copy');
    expect(execCommand).toHaveBeenCalledWith('copy');
    expect(document.querySelectorAll('textarea').length).toBe(0);
  });

  it('returns false and cleans up when Clipboard API is missing and execCommand throws', async () => {
    const execCommand = vi.fn(() => {
      throw new Error('execCommand failure');
    });
    setClipboard(undefined);
    setExecCommand(execCommand);

    const result = await copyToClipboard('throw copy');

    expect(result).toBe(false);
    expect(execCommand).toHaveBeenCalledWith('copy');
    expect(document.querySelectorAll('textarea').length).toBe(0);
  });

  it('returns false when neither Clipboard API nor execCommand is available', async () => {
    setClipboard(undefined);
    setExecCommand(undefined);

    const result = await copyToClipboard('no api');

    expect(result).toBe(false);
    expect(document.querySelectorAll('textarea').length).toBe(0);
  });
});
