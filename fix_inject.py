"""Fix images injection in email.go SendPostStatusUpdate"""
import sys

with open(sys.argv[1], 'r') as f:
    content = f.read()

# Fix 1: Change the DB template path to always inject images
old1 = '\t\t// Replace {{images_with_thumbs}} in HTML body (matches PHP behavior)\n\t\tif imagesWithThumbs != "" {\n\t\t\tbodyHTML = strings.ReplaceAll(bodyHTML, "{{images_with_thumbs}}", imagesWithThumbs)\n\t\t}'

new1 = '''\t\t// Inject images into HTML body (matches PHP behavior)
\t\tif imagesWithThumbs != "" {
\t\t\tif strings.Contains(bodyHTML, "{{images_with_thumbs}}") {
\t\t\t\tbodyHTML = strings.ReplaceAll(bodyHTML, "{{images_with_thumbs}}", imagesWithThumbs)
\t\t\t} else {
\t\t\t\t// Template lacks the placeholder — inject images before the last </div>
\t\t\t\tif idx := strings.LastIndex(bodyHTML, "</div>"); idx >= 0 {
\t\t\t\t\tbodyHTML = bodyHTML[:idx] + imagesWithThumbs + bodyHTML[idx:]
\t\t\t\t} else {
\t\t\t\t\tbodyHTML += imagesWithThumbs
\t\t\t\t}
\t\t\t}
\t\t}'''

if old1 in content:
    content = content.replace(old1, new1, 1)
    print("Fix 1 applied: always inject images")
else:
    print("Fix 1 FAILED")
    # Check what's at lines 357-360
    lines = content.split('\n')
    for i in range(356, min(362, len(lines))):
        print(f"  {i+1}: {repr(lines[i])}")

with open(sys.argv[1], 'w') as f:
    f.write(content)
print("Done")
