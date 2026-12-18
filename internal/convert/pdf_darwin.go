//go:build darwin && cgo

package convert

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework PDFKit
#import <Foundation/Foundation.h>
#import <PDFKit/PDFKit.h>
#include <stdio.h>
#include <math.h>

// Some PDF generators simulate bold by printing the same text over itself.
// Collapse exact repetitions only when PDFKit also sees overlapping glyphs.
static NSString *removeOverprint(PDFSelection *line, PDFPage *page) {
	NSString *text = line.string;
	NSUInteger length = text.length;
	if (length < 8 || length > 512 || [line numberOfTextRangesOnPage:page] != 1) {
		return text;
	}
	NSRange range = [line rangeAtIndex:0 onPage:page];
	// PDFKit's range can include the line separator omitted by line.string.
	if (range.length < length || range.length > length + 1 || NSMaxRange(range) > page.numberOfCharacters) {
		return text;
	}
	for (NSUInteger period = 4; period <= length / 2; period++) {
		if (length % period != 0) {
			continue;
		}
		NSString *prefix = [text substringToIndex:period];
		NSUInteger repeats = 1;
		for (; repeats < length / period; repeats++) {
			NSRange copy = NSMakeRange(repeats * period, period);
			if ([text compare:prefix options:NSLiteralSearch range:copy] != NSOrderedSame) {
				break;
			}
		}
		if (repeats != length / period) {
			continue;
		}
		NSUInteger overlapping = 0;
		for (NSUInteger i = 0; i < period; i++) {
			CGRect a = [page characterBoundsAtIndex:range.location + i];
			CGRect b = [page characterBoundsAtIndex:range.location + (repeats - 1) * period + i];
			if (fabs(CGRectGetMidX(a) - CGRectGetMidX(b)) < 2.0 &&
			    fabs(CGRectGetMidY(a) - CGRectGetMidY(b)) < 2.0) {
				overlapping++;
			}
		}
		if (overlapping * 2 > period) {
			return prefix;
		}
	}
	return text;
}

// PDF glyph runs do not record paragraphs. Infer paragraph boundaries from
// the space between adjacent baselines while keeping PDFKit's reading order.
static NSString *pageText(PDFPage *page) {
	NSUInteger count = page.numberOfCharacters;
	if (count == 0 || count > 300000) {
		return page.string;
	}
	NSArray<PDFSelection *> *lines = [[page selectionForRange:NSMakeRange(0, count)] selectionsByLine];
	if (lines.count == 0) {
		return page.string;
	}
	NSMutableString *result = [NSMutableString string];
	CGRect previous = CGRectNull;
	for (PDFSelection *line in lines) {
		NSString *text = [removeOverprint(line, page) stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet];
		if (text.length == 0) {
			continue;
		}
		CGRect bounds = [line boundsForPage:page];
		if (result.length > 0) {
			CGFloat height = fmax(CGRectGetHeight(previous), CGRectGetHeight(bounds));
			CGFloat separation = fabs(CGRectGetMidY(previous) - CGRectGetMidY(bounds));
			[result appendString:separation > height * 1.55 ? @"\n\n" : @"\n"];
		}
		[result appendString:text];
		previous = bounds;
	}
	return result.length ? result : page.string;
}

static int extractPDF(const void *input, size_t size, size_t maxOutput) {
	@autoreleasepool {
		NSData *data = [NSData dataWithBytesNoCopy:(void *)input length:size freeWhenDone:NO];
		PDFDocument *document = [[PDFDocument alloc] initWithData:data];
		if (!document || document.isLocked || document.pageCount == 0 || document.pageCount > 2000) {
			return 1;
		}
		size_t total = 0;
		for (NSUInteger i = 0; i < document.pageCount; i++) {
			@autoreleasepool {
				NSString *page = [pageText([document pageAtIndex:i]) stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet];
				NSData *text = [page dataUsingEncoding:NSUTF8StringEncoding];
				if (text.length == 0) {
					continue;
				}
				if (text.length + 2 > maxOutput - total) {
					return 2;
				}
				if (total > 0 && fwrite("\n\n", 1, 2, stdout) != 2) {
					return 2;
				}
				if (fwrite(text.bytes, 1, text.length, stdout) != text.length) {
					return 2;
				}
				total += text.length + 2;
			}
		}
		return total > 0 && fflush(stdout) == 0 ? 0 : 1;
	}
}
*/
import "C"

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/text/unicode/norm"
)

const pdfHelper = "--edzet-pdfkit-import"

func init() {
	if len(os.Args) != 2 || os.Args[1] != pdfHelper || os.Getenv("EDZET_PDFKIT_IMPORT") != "1" {
		return
	}
	data, err := io.ReadAll(io.LimitReader(os.Stdin, MaxBinaryBytes+1))
	if err != nil || len(data) == 0 || len(data) > MaxBinaryBytes {
		os.Exit(1)
	}
	os.Exit(int(C.extractPDF(unsafe.Pointer(&data[0]), C.size_t(len(data)), C.size_t(MaxSourceBytes))))
}

func pdf(ctx context.Context, data []byte) (string, error) {
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		return "", fmt.Errorf("invalid PDF header")
	}
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, pdfHelper)
	cmd.Env = []string{"EDZET_PDFKIT_IMPORT=1"}
	cmd.Stdin = bytes.NewReader(data)
	var out limitedOutput
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("PDFKit could not extract text. Check that the PDF is unlocked and contains selectable text.")
	}
	// PDFKit returns logical Unicode text with visual line breaks. Keep blank
	// lines and page breaks, and normalize separators for the Markdown canvas.
	value := strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n\n", "\f", "\n\n").Replace(out.buffer.String())
	var clean strings.Builder
	for _, r := range value {
		if r >= 0xfb50 && r <= 0xfdff || r >= 0xfe70 && r <= 0xfefc {
			// PDF font maps may emit Arabic presentation glyphs. Restore
			// standard Arabic letters without folding unrelated scripts.
			clean.WriteString(norm.NFKC.String(string(r)))
		} else {
			clean.WriteRune(r)
		}
	}
	return strings.TrimSpace(clean.String()) + "\n", nil
}

func pdfAvailable() bool { return true }
