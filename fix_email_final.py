import sys
with open(sys.argv[1], 'r') as f:
    content = f.read()

# Change the DB template path to inject images even without placeholder
old = '\t\t// Replace {{images_with_thumbs}} in HTML body (matches PHP behavior)\n\t\tif imagesWithThumbs != "" {\n\t\t\tbodyHTML = strings.ReplaceAll(bodyHTML, "{{images_with_thumbs}}", imagesWithThumbs)\n\t\t}\n\t\treturn s.sendEmailSMTP(to, subject, bodyPlain, bodyHTML)\n\t}\n\n\t// Hardcoded fallback in 3 languages'

new = '''\t\t// Inject images into HTML body
\t\tif imagesWithThumbs != "" {
\t\t\tif strings.Contains(bodyHTML, "{{images_with_thumbs}}") {
\t\t\t\tbodyHTML = strings.ReplaceAll(bodyHTML, "{{images_with_thumbs}}", imagesWithThumbs)
\t\t\t} else {
\t\t\t\tif idx := strings.LastIndex(bodyHTML, "</div>"); idx >= 0 {
\t\t\t\t\tbodyHTML = bodyHTML[:idx] + imagesWithThumbs + bodyHTML[idx:]
\t\t\t\t} else { bodyHTML += imagesWithThumbs }
\t\t\t}
\t\t}
\t\treturn s.sendEmailSMTP(to, subject, bodyPlain, bodyHTML)
\t}

\t// Hardcoded fallback in 3 languages'''

if old in content:
    content = content.replace(old, new, 1)
    print("DB template path fixed")
else:
    print("DB template path NOT FOUND")

# Also fix the fallback send loop
old2 = '\t\tbodyHTML := fb.bodyHTML\n\t\tif imagesWithThumbs != "" {\n\t\t\tbodyHTML = strings.ReplaceAll(bodyHTML, "{{images_with_thumbs}}", imagesWithThumbs)\n\t\t}\n\t\treturn s.sendEmailSMTP(to, fb.subject, fb.bodyPlain, bodyHTML)'
new2 = '''\t\tbodyHTML := fb.bodyHTML
\t\tif imagesWithThumbs != "" {
\t\t\tif strings.Contains(bodyHTML, "{{images_with_thumbs}}") {
\t\t\t\tbodyHTML = strings.ReplaceAll(bodyHTML, "{{images_with_thumbs}}", imagesWithThumbs)
\t\t\t} else {
\t\t\t\tif idx := strings.LastIndex(bodyHTML, "</div>"); idx >= 0 {
\t\t\t\t\tbodyHTML = bodyHTML[:idx] + imagesWithThumbs + bodyHTML[idx:]
\t\t\t\t} else { bodyHTML += imagesWithThumbs }
\t\t\t}
\t\t}
\t\treturn s.sendEmailSMTP(to, fb.subject, fb.bodyPlain, bodyHTML)'''

if old2 in content:
    content = content.replace(old2, new2, 1)
    print("Fallback send loop fixed")
else:
    print("Fallback send loop NOT FOUND")

with open(sys.argv[1], 'w') as f:
    f.write(content)
print("Done")
