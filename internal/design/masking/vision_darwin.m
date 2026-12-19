//go:build darwin && cgo

#import <Foundation/Foundation.h>
#import <CoreGraphics/CoreGraphics.h>
#import <CoreImage/CoreImage.h>
#import <CoreVideo/CoreVideo.h>
#import <ImageIO/ImageIO.h>
#import <Vision/Vision.h>

#include <limits.h>
#include <math.h>
#include <stdlib.h>
#include <string.h>

#include "vision_darwin.h"

enum { kMaxPixelSize = 4096, kMaxLabels = 256 };

static void EdzetFail(EdzetSegmentResult *out, int status, NSString *message) {
	out->status = status;
	free(out->message);
	out->message = strdup(message.UTF8String ?: "segmentation failed");
}

static NSString *EdzetDescribe(NSError *error, NSString *fallback) {
	NSString *text = error.localizedDescription;
	return text.length > 0 ? text : fallback;
}

// EdzetDecode returns a +1 CGImage upright and capped at kMaxPixelSize, so EXIF
// orientation matches how browsers draw the same bytes.
static CGImageRef EdzetDecode(const unsigned char *data, size_t length, EdzetSegmentResult *out) {
	if (data == NULL || length == 0) {
		EdzetFail(out, EdzetStatusUnsupportedFormat, @"unsupported image format");
		return NULL;
	}
	CFDataRef bytes = CFDataCreate(kCFAllocatorDefault, data, (CFIndex)length);
	CGImageSourceRef source = bytes ? CGImageSourceCreateWithData(bytes, NULL) : NULL;
	if (bytes) {
		CFRelease(bytes);
	}
	if (source == NULL || CGImageSourceGetCount(source) == 0) {
		if (source) {
			CFRelease(source);
		}
		EdzetFail(out, EdzetStatusUnsupportedFormat, @"unsupported image format");
		return NULL;
	}
	CFStringRef type = CGImageSourceGetType(source);
	if (type != NULL && CFStringCompare(type, CFSTR("public.svg-image"), 0) == kCFCompareEqualTo) {
		CFRelease(source);
		EdzetFail(out, EdzetStatusUnsupportedFormat, @"unsupported image format");
		return NULL;
	}

	// The thumbnail API can enlarge small images, so never ask for more than the stored size.
	int maxSize = kMaxPixelSize;
	NSDictionary *properties = (__bridge_transfer NSDictionary *)CGImageSourceCopyPropertiesAtIndex(source, 0, NULL);
	int storedWidth = [properties[(__bridge NSString *)kCGImagePropertyPixelWidth] intValue];
	int storedHeight = [properties[(__bridge NSString *)kCGImagePropertyPixelHeight] intValue];
	if (storedWidth > 0 && storedHeight > 0) {
		maxSize = MIN(kMaxPixelSize, MAX(storedWidth, storedHeight));
	}
	NSDictionary *options = @{
		(__bridge NSString *)kCGImageSourceCreateThumbnailFromImageAlways: @YES,
		(__bridge NSString *)kCGImageSourceCreateThumbnailWithTransform: @YES,
		(__bridge NSString *)kCGImageSourceShouldCacheImmediately: @YES,
		(__bridge NSString *)kCGImageSourceThumbnailMaxPixelSize: @(maxSize),
	};
	CGImageRef image = CGImageSourceCreateThumbnailAtIndex(source, 0, (__bridge CFDictionaryRef)options);
	CFRelease(source);
	if (image == NULL || CGImageGetWidth(image) == 0 || CGImageGetHeight(image) == 0) {
		if (image) {
			CGImageRelease(image);
		}
		EdzetFail(out, EdzetStatusUnsupportedFormat, @"unsupported image format");
		return NULL;
	}
	out->width = (int)CGImageGetWidth(image);
	out->height = (int)CGImageGetHeight(image);
	return image;
}

typedef struct {
	int id;
	long count;
	int minX, minY, maxX, maxY;
} EdzetLabel;

// EdzetLabels measures every label in the instance buffer (row 0 is the top).
static void EdzetLabels(CVPixelBufferRef buffer, EdzetLabel labels[kMaxLabels], int *width, int *height) {
	memset(labels, 0, sizeof(EdzetLabel) * kMaxLabels);
	for (int i = 0; i < kMaxLabels; i++) {
		labels[i].id = i;
		labels[i].minX = labels[i].minY = INT_MAX;
		labels[i].maxX = labels[i].maxY = -1;
	}
	CVPixelBufferLockBaseAddress(buffer, kCVPixelBufferLock_ReadOnly);
	*width = (int)CVPixelBufferGetWidth(buffer);
	*height = (int)CVPixelBufferGetHeight(buffer);
	const unsigned char *base = CVPixelBufferGetBaseAddress(buffer);
	size_t stride = CVPixelBufferGetBytesPerRow(buffer);
	if (base != NULL && *width > 0 && *height > 0) {
		for (int y = 0; y < *height; y++) {
			const unsigned char *row = base + (size_t)y * stride;
			for (int x = 0; x < *width; x++) {
				EdzetLabel *label = &labels[row[x]];
				label->count++;
				label->minX = MIN(label->minX, x);
				label->maxX = MAX(label->maxX, x);
				label->minY = MIN(label->minY, y);
				label->maxY = MAX(label->maxY, y);
			}
		}
	}
	CVPixelBufferUnlockBaseAddress(buffer, kCVPixelBufferLock_ReadOnly);
}

static int EdzetLabelAt(CVPixelBufferRef buffer, int x, int y) {
	CVPixelBufferLockBaseAddress(buffer, kCVPixelBufferLock_ReadOnly);
	const unsigned char *base = CVPixelBufferGetBaseAddress(buffer);
	int value = base != NULL ? base[(size_t)y * CVPixelBufferGetBytesPerRow(buffer) + x] : 0;
	CVPixelBufferUnlockBaseAddress(buffer, kCVPixelBufferLock_ReadOnly);
	return value;
}

static int EdzetClampInt(double value, int low, int high) {
	if (!(value > low)) {
		return low;
	}
	return value > high ? high : (int)value;
}

static void EdzetPublishInstances(EdzetSegmentResult *out, NSIndexSet *all, EdzetLabel labels[kMaxLabels], int width, int height) {
	NSMutableArray<NSNumber *> *ids = [NSMutableArray array];
	[all enumerateIndexesUsingBlock:^(NSUInteger index, BOOL *stop) {
		if (index > 0 && index < kMaxLabels && labels[index].count > 0) {
			[ids addObject:@(index)];
		}
	}];
	free(out->instances);
	out->instances = NULL;
	out->instanceCount = 0;
	if (ids.count == 0 || width <= 0 || height <= 0) {
		return;
	}
	out->instances = calloc(ids.count, sizeof(EdzetInstance));
	if (out->instances == NULL) {
		return;
	}
	out->instanceCount = (int)ids.count;
	for (NSUInteger i = 0; i < ids.count; i++) {
		EdzetLabel *label = &labels[ids[i].intValue];
		EdzetInstance *item = &out->instances[i];
		item->id = label->id;
		item->x = (double)label->minX / width;
		item->y = (double)label->minY / height;
		item->w = (double)(label->maxX - label->minX + 1) / width;
		item->h = (double)(label->maxY - label->minY + 1) / height;
	}
}

static BOOL EdzetHasInstance(EdzetSegmentResult *out, int id) {
	for (int i = 0; i < out->instanceCount; i++) {
		if (out->instances[i].id == id) {
			return YES;
		}
	}
	return NO;
}

// EdzetSelect resolves the explicit IDs, point and box to Vision instance IDs.
static NSIndexSet *EdzetSelect(CVPixelBufferRef labelBuffer, EdzetLabel labels[kMaxLabels], int lw, int lh, EdzetSegmentResult *out,
	const int *ids, int idCount, int hasPoint, double px, double py, int hasBox, double bx, double by, double bw, double bh) {
	NSMutableIndexSet *selected = [NSMutableIndexSet indexSet];
	for (int i = 0; i < idCount; i++) {
		if (EdzetHasInstance(out, ids[i])) {
			[selected addIndex:(NSUInteger)ids[i]];
		}
	}
	if (hasPoint) {
		int cx = EdzetClampInt(px * lw, 0, lw - 1);
		int cy = EdzetClampInt(py * lh, 0, lh - 1);
		int hit = EdzetLabelAt(labelBuffer, cx, cy);
		if (hit == 0) {
			// Tolerate a click that lands just outside an instance.
			int reach = MAX(2, (int)ceil(0.015 * MAX(lw, lh)));
			double nearest = (double)reach * reach + 1;
			CVPixelBufferLockBaseAddress(labelBuffer, kCVPixelBufferLock_ReadOnly);
			const unsigned char *base = CVPixelBufferGetBaseAddress(labelBuffer);
			size_t stride = CVPixelBufferGetBytesPerRow(labelBuffer);
			for (int y = MAX(0, cy - reach); y <= MIN(lh - 1, cy + reach); y++) {
				for (int x = MAX(0, cx - reach); x <= MIN(lw - 1, cx + reach); x++) {
					int label = base[(size_t)y * stride + x];
					double distance = (double)(x - cx) * (x - cx) + (double)(y - cy) * (y - cy);
					if (label != 0 && distance < nearest) {
						nearest = distance;
						hit = label;
					}
				}
			}
			CVPixelBufferUnlockBaseAddress(labelBuffer, kCVPixelBufferLock_ReadOnly);
		}
		if (hit == 0) {
			double best = 0.05;
			for (int i = 0; i < out->instanceCount; i++) {
				EdzetInstance *item = &out->instances[i];
				double distance = hypot(item->x + item->w / 2 - px, item->y + item->h / 2 - py);
				if (distance <= best) {
					best = distance;
					hit = item->id;
				}
			}
		}
		if (hit > 0 && EdzetHasInstance(out, hit)) {
			[selected addIndex:(NSUInteger)hit];
		}
	}
	if (hasBox) {
		int x0 = EdzetClampInt(floor(bx * lw), 0, lw), x1 = EdzetClampInt(ceil((bx + bw) * lw), 0, lw);
		int y0 = EdzetClampInt(floor(by * lh), 0, lh), y1 = EdzetClampInt(ceil((by + bh) * lh), 0, lh);
		long area = (long)(x1 - x0) * (y1 - y0);
		if (area > 0) {
			long inside[kMaxLabels];
			memset(inside, 0, sizeof(inside));
			CVPixelBufferLockBaseAddress(labelBuffer, kCVPixelBufferLock_ReadOnly);
			const unsigned char *base = CVPixelBufferGetBaseAddress(labelBuffer);
			size_t stride = CVPixelBufferGetBytesPerRow(labelBuffer);
			for (int y = y0; y < y1; y++) {
				for (int x = x0; x < x1; x++) {
					inside[base[(size_t)y * stride + x]]++;
				}
			}
			CVPixelBufferUnlockBaseAddress(labelBuffer, kCVPixelBufferLock_ReadOnly);
			for (int i = 0; i < out->instanceCount; i++) {
				int id = out->instances[i].id;
				// Select instances that are mostly boxed, or boxes that mostly sit inside one.
				if (inside[id] > 0 && (inside[id] * 4 >= labels[id].count || inside[id] * 4 >= area)) {
					[selected addIndex:(NSUInteger)id];
				}
			}
		}
	}
	return selected;
}

// EdzetRenderMask scales buffer to the image size and returns 8-bit mask values.
static unsigned char *EdzetRenderMask(CVPixelBufferRef buffer, int width, int height, double *coverage, NSString **failure) {
	NSDictionary *colorless = @{kCIImageColorSpace: [NSNull null]};
	CIImage *image = [CIImage imageWithCVPixelBuffer:buffer options:colorless];
	CGRect extent = image.extent;
	if (extent.size.width <= 0 || extent.size.height <= 0) {
		*failure = @"Vision returned an empty mask";
		return NULL;
	}
	if ((int)extent.size.width != width || (int)extent.size.height != height) {
		// Clamp first so bilinear scaling cannot darken the outermost pixels.
		image = [[image imageByClampingToExtent] imageByApplyingTransform:CGAffineTransformMake(
			width / extent.size.width, 0, 0, height / extent.size.height,
			-extent.origin.x * width / extent.size.width, -extent.origin.y * height / extent.size.height)];
		image = [image imageByCroppingToRect:CGRectMake(0, 0, width, height)];
	}
	CIContext *context = [CIContext contextWithOptions:@{
		kCIContextWorkingColorSpace: [NSNull null],
		kCIContextOutputColorSpace: [NSNull null],
	}];
	size_t count = (size_t)width * height;
	float *floats = malloc(count * sizeof(float));
	unsigned char *bytes = malloc(count);
	if (floats == NULL || bytes == NULL) {
		free(floats);
		free(bytes);
		*failure = @"out of memory";
		return NULL;
	}
	[context render:image toBitmap:floats rowBytes:(size_t)width * sizeof(float) bounds:CGRectMake(0, 0, width, height)
		format:kCIFormatRf colorSpace:NULL];
	double total = 0;
	for (size_t i = 0; i < count; i++) {
		float value = floats[i];
		value = isnan(value) ? 0 : fminf(1, fmaxf(0, value));
		bytes[i] = (unsigned char)lrintf(value * 255);
		total += bytes[i];
	}
	free(floats);
	*coverage = total / (255.0 * count);
	return bytes;
}

static BOOL EdzetEncodePNG(unsigned char *gray, int width, int height, EdzetSegmentResult *out) {
	CGColorSpaceRef space = CGColorSpaceCreateDeviceGray();
	CGDataProviderRef provider = CGDataProviderCreateWithData(NULL, gray, (size_t)width * height, NULL);
	CGImageRef image = CGImageCreate(width, height, 8, 8, (size_t)width, space, kCGImageAlphaNone | kCGBitmapByteOrderDefault,
		provider, NULL, false, kCGRenderingIntentDefault);
	CGDataProviderRelease(provider);
	CGColorSpaceRelease(space);
	if (image == NULL) {
		return NO;
	}
	NSMutableData *encoded = [NSMutableData data];
	CGImageDestinationRef destination = CGImageDestinationCreateWithData((__bridge CFMutableDataRef)encoded, CFSTR("public.png"), 1, NULL);
	BOOL ok = NO;
	if (destination != NULL) {
		CGImageDestinationAddImage(destination, image, NULL);
		ok = CGImageDestinationFinalize(destination);
		CFRelease(destination);
	}
	CGImageRelease(image);
	if (!ok || encoded.length == 0) {
		return NO;
	}
	out->png = malloc(encoded.length);
	if (out->png == NULL) {
		return NO;
	}
	memcpy(out->png, encoded.bytes, encoded.length);
	out->pngLength = encoded.length;
	return YES;
}

static BOOL EdzetPublishMask(CVPixelBufferRef buffer, EdzetSegmentResult *out) {
	NSString *failure = nil;
	double coverage = 0;
	unsigned char *gray = EdzetRenderMask(buffer, out->width, out->height, &coverage, &failure);
	if (gray == NULL) {
		EdzetFail(out, EdzetStatusFailed, failure ?: @"could not render the mask");
		return NO;
	}
	out->coverage = coverage;
	BOOL ok = EdzetEncodePNG(gray, out->width, out->height, out);
	free(gray);
	if (!ok) {
		EdzetFail(out, EdzetStatusFailed, @"could not encode the mask");
	}
	return ok;
}

static void EdzetForeground(CGImageRef image, int target, int detectOnly, const int *ids, int idCount,
	int hasPoint, double px, double py, int hasBox, double bx, double by, double bw, double bh, EdzetSegmentResult *out) {
	if (@available(macOS 14.0, *)) {
		VNImageRequestHandler *handler = [[VNImageRequestHandler alloc] initWithCGImage:image options:@{}];
		VNGenerateForegroundInstanceMaskRequest *request = [[VNGenerateForegroundInstanceMaskRequest alloc] init];
		NSError *error = nil;
		if (![handler performRequests:@[request] error:&error]) {
			EdzetFail(out, EdzetStatusFailed, EdzetDescribe(error, @"Vision could not analyze the image"));
			return;
		}
		VNInstanceMaskObservation *observation = request.results.firstObject;
		if (observation == nil || observation.allInstances.count == 0) {
			return; // Nothing was found: no instances, coverage 0.
		}
		EdzetLabel labels[kMaxLabels];
		int lw = 0, lh = 0;
		EdzetLabels(observation.instanceMask, labels, &lw, &lh);
		EdzetPublishInstances(out, observation.allInstances, labels, lw, lh);
		if (detectOnly) {
			return;
		}
		NSIndexSet *selected = observation.allInstances;
		if (target == EdzetTargetObject) {
			selected = EdzetSelect(observation.instanceMask, labels, lw, lh, out, ids, idCount, hasPoint, px, py, hasBox, bx, by, bw, bh);
			if (selected.count == 0) {
				return;
			}
		}
		error = nil;
		CVPixelBufferRef mask = [observation generateScaledMaskForImageForInstances:selected fromRequestHandler:handler error:&error];
		if (mask == NULL) {
			EdzetFail(out, EdzetStatusFailed, EdzetDescribe(error, @"Vision could not render the mask"));
			return;
		}
		EdzetPublishMask(mask, out);
		CVPixelBufferRelease(mask);
	} else {
		EdzetFail(out, EdzetStatusUnavailable, @"subject masking requires macOS 14 or later");
	}
}

static void EdzetPerson(CGImageRef image, EdzetSegmentResult *out) {
	if (@available(macOS 12.0, *)) {
		VNImageRequestHandler *handler = [[VNImageRequestHandler alloc] initWithCGImage:image options:@{}];
		VNGeneratePersonSegmentationRequest *request = [[VNGeneratePersonSegmentationRequest alloc] init];
		request.qualityLevel = VNGeneratePersonSegmentationRequestQualityLevelAccurate;
		request.outputPixelFormat = kCVPixelFormatType_OneComponent8;
		NSError *error = nil;
		if (![handler performRequests:@[request] error:&error]) {
			EdzetFail(out, EdzetStatusFailed, EdzetDescribe(error, @"Vision could not analyze the image"));
			return;
		}
		VNPixelBufferObservation *observation = request.results.firstObject;
		if (observation == nil || observation.pixelBuffer == NULL) {
			return;
		}
		EdzetPublishMask(observation.pixelBuffer, out);
	} else {
		EdzetFail(out, EdzetStatusUnavailable, @"person masking requires macOS 12 or later");
	}
}

void EdzetSegment(const unsigned char *data, size_t length, int target, int detectOnly,
	const int *ids, int idCount, int hasPoint, double px, double py,
	int hasBox, double bx, double by, double bw, double bh, EdzetSegmentResult *out) {
	memset(out, 0, sizeof(*out));
	@autoreleasepool {
		CGImageRef image = EdzetDecode(data, length, out);
		if (image == NULL) {
			return;
		}
		if (detectOnly || target != EdzetTargetPerson) {
			EdzetForeground(image, target, detectOnly, ids, idCount, hasPoint, px, py, hasBox, bx, by, bw, bh, out);
		} else {
			EdzetPerson(image, out);
		}
		CGImageRelease(image);
	}
}

void EdzetFreeResult(EdzetSegmentResult *result) {
	free(result->message);
	free(result->png);
	free(result->instances);
	memset(result, 0, sizeof(*result));
}
