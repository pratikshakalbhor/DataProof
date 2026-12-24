// App.test.jsx — Tests for App component without react-router-dom resolution issues.
// react-router-dom v7 uses ESM exports that CRA v5's babel-jest cannot resolve.

// Polyfill TextEncoder/TextDecoder for jsPDF compatibility in Node test env
if (typeof globalThis.TextEncoder === 'undefined') {
  globalThis.TextEncoder = require('util').TextEncoder;
}
if (typeof globalThis.TextDecoder === 'undefined') {
  globalThis.TextDecoder = require('util').TextDecoder;
}

jest.mock('react-router-dom', () => {
  return {
    useNavigate: () => jest.fn(),
    useLocation: () => ({ pathname: '/', search: '', hash: '' }),
    useParams: () => ({}),
    Routes: ({ children }) => children,
    Route: ({ children, element }) => element,
    Navigate: () => null,
    Link: ({ children }) => children,
  };
}, { virtual: true });

jest.mock('jspdf', () => {
  return function mockJSPDF() {
    this.addPage = jest.fn();
    this.setFont = jest.fn();
    this.setTextColor = jest.fn();
    this.text = jest.fn();
    this.Cell = jest.fn();
    this.Ln = jest.fn();
    this.MultiCell = jest.fn();
    this.ImageOptions = jest.fn();
    this.SetY = jest.fn();
    this.Rect = jest.fn();
    this.SetFillColor = jest.fn();
    this.CellFormat = jest.fn();
    this.output = jest.fn(() => new Uint8Array(0));
    this.registerImageOptionsReader = jest.fn();
  };
});

jest.mock('jspdf-autotable', () => ({}));

import '@testing-library/jest-dom';
import React from 'react';
import { render, screen } from '@testing-library/react';
import App from './App';

const localStorageMock = {
  getItem: jest.fn(() => null),
  setItem: jest.fn(),
  removeItem: jest.fn(),
  clear: jest.fn(),
};
global.localStorage = localStorageMock;

describe('App', () => {
  beforeEach(() => {
    jest.clearAllMocks();
    localStorageMock.getItem.mockReturnValue(null);
  });

  test('renders Login when not authenticated', () => {
    render(<App />);
    expect(screen.getByText(/Connect & Sign In/i)).toBeInTheDocument();
  });

  test('does not crash on mount', () => {
    const { container } = render(<App />);
    expect(container).toBeInTheDocument();
  });
});