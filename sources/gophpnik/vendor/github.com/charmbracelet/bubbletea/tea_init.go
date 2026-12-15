package tea

// GoPHPnik: terminal initialization is deferred until gman() opens the UI.
// Importing the editor must not read stdin or emit OSC/DSR probes.
// internal/gman.Run selects a background before rendering.
