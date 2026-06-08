"""Fix email.go SendPostStatusUpdate fallback templates"""
import sys

with open(sys.argv[1], 'r') as f:
    lines = f.readlines()

changes = []
for i, line in enumerate(lines):
    sline = line.rstrip('\n\r')

    # Line 372: en bodyPlain (0-indexed: 371)
    if i == 371 and 'bodyPlain: fmt.Sprintf("Your listing' in sline:
        old_end = ', listingTitle, status, reason, listingURL)'
        new_end = ', listingTitle, status, reason, listingURL, imagesStatusList)'
        if old_end in sline:
            lines[i] = sline.replace(
                '\\n\\n\\u2014 PronaAL"',
                '\\n\\nImages:\\n%s\\n\\n\\u2014 PronaAL"'
            ).replace(old_end, new_end) + '\n'
            changes.append(f"Line {i+1}: en bodyPlain")

    # Line 373: en bodyHTML
    elif i == 372 and 'bodyHTML:  fmt.Sprintf(' in sline and 'Listing Status Update' in sline:
        if 'images_with_thumbs' not in sline:
            lines[i] = sline.replace(
                '<hr>',
                "<div style='margin-top:16px;'>{{images_with_thumbs}}</div><hr>"
            ) + '\n'
            changes.append(f"Line {i+1}: en bodyHTML")

    # Line 377: al bodyPlain
    elif i == 376 and 'bodyPlain: fmt.Sprintf("Prona juaj' in sline:
        old_end = ', listingTitle, status, reason, listingURL)'
        new_end = ', listingTitle, status, reason, listingURL, imagesStatusList)'
        if old_end in sline:
            lines[i] = sline.replace(
                '\\n\\n\\u2014 PronaAL"',
                '\\n\\nImazhet:\\n%s\\n\\n\\u2014 PronaAL"'
            ).replace(old_end, new_end) + '\n'
            changes.append(f"Line {i+1}: al bodyPlain")

    # Line 378: al bodyHTML
    elif i == 377 and 'bodyHTML:  fmt.Sprintf(' in sline and 'P\\u00ebrdit\\u00ebsim' in sline:
        if 'images_with_thumbs' not in sline:
            lines[i] = sline.replace(
                '<hr>',
                "<div style='margin-top:16px;'>{{images_with_thumbs}}</div><hr>"
            ) + '\n'
            changes.append(f"Line {i+1}: al bodyHTML")

    # Line 382: it bodyPlain
    elif i == 381 and 'bodyPlain: fmt.Sprintf("Il tuo annuncio' in sline:
        old_end = ', listingTitle, status, reason, listingURL)'
        new_end = ', listingTitle, status, reason, listingURL, imagesStatusList)'
        if old_end in sline:
            lines[i] = sline.replace(
                '\\n\\n\\u2014 PronaAL"',
                '\\n\\nImmagini:\\n%s\\n\\n\\u2014 PronaAL"'
            ).replace(old_end, new_end) + '\n'
            changes.append(f"Line {i+1}: it bodyPlain")

    # Line 383: it bodyHTML
    elif i == 382 and 'bodyHTML:  fmt.Sprintf(' in sline and 'Aggiornamento stato annuncio' in sline:
        if 'images_with_thumbs' not in sline:
            lines[i] = sline.replace(
                '<hr>',
                "<div style='margin-top:16px;'>{{images_with_thumbs}}</div><hr>"
            ) + '\n'
            changes.append(f"Line {i+1}: it bodyHTML")

    # Line 391: fallback send loop
    elif i == 390 and 'return s.sendEmailSMTP(to, fb.subject, fb.bodyPlain, fb.bodyHTML)' in sline:
        indent = sline[:len(sline) - len(sline.lstrip())]
        new_lines = [
            indent + 'bodyHTML := fb.bodyHTML\n',
            indent + 'if imagesWithThumbs != "" {\n',
            indent + '\tbodyHTML = strings.ReplaceAll(bodyHTML, "{{images_with_thumbs}}", imagesWithThumbs)\n',
            indent + '}\n',
            indent + 'return s.sendEmailSMTP(to, fb.subject, fb.bodyPlain, bodyHTML)\n',
        ]
        lines[i:i+1] = new_lines
        changes.append(f"Line {i+1}: fallback send loop")

with open(sys.argv[1], 'w') as f:
    f.writelines(lines)

print(f"Changes: {len(changes)}")
for c in changes:
    print(f"  {c}")
