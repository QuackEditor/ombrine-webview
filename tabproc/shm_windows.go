package tabproc

// DefaultShm is the frame memory of a tab process. Windows commits a
// section's memory when it is made (charged to RAM and page file even
// before use), so this holds just two 3840x2160 frames; a larger
// viewport fails to resize. TODO.md: reserve and commit as frames grow.
const DefaultShm = 2 * 3840 * 2160 * 4
