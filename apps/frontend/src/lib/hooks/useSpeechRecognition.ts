'use client';

import { useState, useEffect, useRef, useCallback } from 'react';

// Web Speech API interface definitions for zero-any type safety
interface SpeechRecognitionErrorEvent extends Event {
  readonly error: string;
  readonly message?: string;
}

interface SpeechRecognitionEvent extends Event {
  readonly resultIndex: number;
  readonly results: SpeechRecognitionResultList;
}

interface SpeechRecognitionInstance extends EventTarget {
  continuous: boolean;
  interimResults: boolean;
  lang: string;
  start: () => void;
  stop: () => void;
  abort: () => void;
  onstart: ((this: SpeechRecognitionInstance, ev: Event) => void) | null;
  onresult: ((this: SpeechRecognitionInstance, ev: SpeechRecognitionEvent) => void) | null;
  onerror: ((this: SpeechRecognitionInstance, ev: SpeechRecognitionErrorEvent) => void) | null;
  onend: ((this: SpeechRecognitionInstance, ev: Event) => void) | null;
}

type SpeechRecognitionConstructor = new () => SpeechRecognitionInstance;

interface IWindowWithSpeech extends Window {
  SpeechRecognition?: SpeechRecognitionConstructor;
  webkitSpeechRecognition?: SpeechRecognitionConstructor;
}

export interface UseSpeechRecognitionReturn {
  isListening: boolean;
  transcript: string;
  interimTranscript: string;
  isSupported: boolean;
  error: string | null;
  startListening: () => void;
  stopListening: () => void;
  resetTranscript: () => void;
}

function formatSpeechError(code: string): string {
  switch (code) {
    case 'not-allowed':
      return 'Microphone permission denied. Please allow microphone access in your browser settings.';
    case 'audio-capture':
      return 'No microphone detected. Please connect a microphone and try again.';
    case 'network':
      return 'Voice recognition failed due to a network error with the browser speech service.';
    case 'service-not-allowed':
      return 'Voice recognition is blocked or unavailable in this browser.';
    default:
      return `Voice recognition error: ${code}`;
  }
}

export function useSpeechRecognition(): UseSpeechRecognitionReturn {
  const [isListening, setIsListening] = useState<boolean>(false);
  const [transcript, setTranscript] = useState<string>('');
  const [interimTranscript, setInterimTranscript] = useState<string>('');
  const [error, setError] = useState<string | null>(null);
  const [isSupported, setIsSupported] = useState<boolean>(false);

  const recognitionRef = useRef<SpeechRecognitionInstance | null>(null);

  useEffect(() => {
    if (typeof window === 'undefined') return;

    const win = window as unknown as IWindowWithSpeech;
    const SpeechConstructor = win.SpeechRecognition || win.webkitSpeechRecognition;

    if (SpeechConstructor) {
      setIsSupported(true);
      try {
        const recognition = new SpeechConstructor();
        recognition.continuous = true;
        recognition.interimResults = true;
        recognition.lang = 'en-US';

        recognition.onstart = () => {
          setIsListening(true);
          setError(null);
        };

        recognition.onresult = (event: SpeechRecognitionEvent) => {
          let finalChunk = '';
          let interimChunk = '';
          for (let i = event.resultIndex; i < event.results.length; i++) {
            const result = event.results[i];
            const piece = result?.[0]?.transcript;
            if (!piece) continue;
            if (result.isFinal) {
              finalChunk += piece;
            } else {
              interimChunk += piece;
            }
          }
          setInterimTranscript(interimChunk.trim());
          if (finalChunk.trim()) {
            setTranscript(finalChunk.trim());
          }
        };

        recognition.onerror = (event: SpeechRecognitionErrorEvent) => {
          // Don't treat user abort or silence timeout as fatal errors
          if (event.error !== 'no-speech' && event.error !== 'aborted') {
            setError(formatSpeechError(event.error));
          }
          setInterimTranscript('');
          setIsListening(false);
        };

        recognition.onend = () => {
          setInterimTranscript('');
          setIsListening(false);
        };

        recognitionRef.current = recognition;
      } catch (err: unknown) {
        console.error('Failed to initialize SpeechRecognition:', err);
        setIsSupported(false);
      }
    } else {
      setIsSupported(false);
    }

    return () => {
      if (recognitionRef.current) {
        try {
          recognitionRef.current.abort();
        } catch {
          // ignore cleanup abort error
        }
        recognitionRef.current = null;
      }
    };
  }, []);

  const startListening = useCallback(() => {
    if (!recognitionRef.current || !isSupported) {
      setError('Speech recognition is not supported in this browser.');
      return;
    }

    try {
      setError(null);
      setInterimTranscript('');
      recognitionRef.current.start();
    } catch (err: unknown) {
      const errName = err instanceof DOMException ? err.name : '';
      if (errName === 'InvalidStateError') {
        setIsListening(true);
        return;
      }
      setIsListening(false);
      setError('Could not start voice recognition. Please check microphone permissions.');
    }
  }, [isSupported]);

  const stopListening = useCallback(() => {
    if (!recognitionRef.current) return;
    try {
      recognitionRef.current.stop();
      setInterimTranscript('');
      setIsListening(false);
    } catch {
      // ignore
    }
  }, []);

  const resetTranscript = useCallback(() => {
    setTranscript('');
  }, []);

  return {
    isListening,
    transcript,
    interimTranscript,
    isSupported,
    error,
    startListening,
    stopListening,
    resetTranscript,
  };
}

