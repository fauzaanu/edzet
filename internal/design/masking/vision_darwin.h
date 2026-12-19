//go:build darwin && cgo

#ifndef EDZET_VISION_DARWIN_H
#define EDZET_VISION_DARWIN_H

#include <stddef.h>

// Segmentation targets.
enum {
	EdzetTargetSubject = 0,
	EdzetTargetPerson = 1,
	EdzetTargetObject = 2,
};

// Result categories reported through EdzetSegmentResult.status.
enum {
	EdzetStatusOK = 0,
	EdzetStatusUnsupportedFormat = 1,
	EdzetStatusFailed = 2,
	EdzetStatusUnavailable = 3,
};

typedef struct {
	int id; // 1-based Vision instance identifier
	double x, y, w, h; // normalized 0..1, top-left origin
} EdzetInstance;

typedef struct {
	int status;
	char *message; // malloc'd; set when status != EdzetStatusOK
	unsigned char *png; // malloc'd opaque 8-bit grayscale PNG; NULL when detecting or empty
	size_t pngLength;
	int width, height; // decoded (oriented, capped) image size in pixels
	double coverage; // mean mask value in 0..1
	EdzetInstance *instances; // malloc'd
	int instanceCount;
} EdzetSegmentResult;

// EdzetSegment decodes data (honoring EXIF orientation, capped at 4096 px) and
// runs Apple Vision. point and box are normalized with a top-left origin.
void EdzetSegment(const unsigned char *data, size_t length, int target, int detectOnly,
	const int *ids, int idCount, int hasPoint, double px, double py,
	int hasBox, double bx, double by, double bw, double bh, EdzetSegmentResult *out);

void EdzetFreeResult(EdzetSegmentResult *result);

#endif
