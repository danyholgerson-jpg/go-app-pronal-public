"""Fix the SendPostStatusUpdate fallback templates in email.go"""
import sys

with open(sys.argv[1], 'r') as f:
    lines = f.readlines()

changes = 0
for i in range(len(lines)):
    line = lines[i]
    
    # en bodyPlain - add imagesStatusList
    if 'bodyPlain: fmt.Sprintf("Your listing' in line and 'Images:' not in line:
        lines[i] = line.replace('\u2014 PronaAL"', 'Images:\\n%s\\n\\n\u2014 PronaAL"')
        lines[i] = lines[i].replace(
            ', listingTitle, status, reason, listingURL)',
            ', listingTitle, status, reason, listingURL, imagesStatusList)'
        )
        changes += 1
        continue
    
    # en bodyHTML - add images_with_thumbs
    if 'bodyHTML:  fmt.Sprintf("<div' in line and 'Listing Status Update</h2>' in line:
        if 'images_with_thumbs' not in line:
            lines[i] = line.replace(
                '<hr>',
                "<div style='margin-top:16px;'>{{images_with_thumbs}}</div><hr>"
            )
            changes += 1
        continue
    
    # al bodyPlain
    if 'bodyPlain: fmt.Sprintf("Prona juaj' in line and 'Imazhet:' not in line:
        lines[i] = line.replace('\u2014 PronaAL"', 'Imazhet:\\n%s\\n\\n\u2014 PronaAL"')
        lines[i] = lines[i].replace(
            ', listingTitle, status, reason, listingURL)',
            ', listingTitle, status, reason, listingURL, imagesStatusList)'
        )
        changes += 1
        continue
    
    # al bodyHTML
    if 'bodyHTML:  fmt.Sprintf("<div' in line and 'P\u00ebrdit\u00ebsim' in line:
        if 'images_with_thumbs' not in line:
            lines[i] = line.replace(
                '<hr>',
                "<div style='margin-top:16px;'>{{images_with_thumbs}}</div><hr>"
            )
            changes += 1
        continue
    
    # it bodyPlain
    if 'bodyPlain: fmt.Sprintf("Il tuo annuncio' in line and 'Immagini:' not in line:
        lines[i] = line.replace('\u2014 PronaAL"', 'Immagini:\\n%s\\n\\n\u2014 PronaAL"')
        lines[i] = lines[i].replace(
            ', listingTitle, status, reason, listingURL)',
            ', listingTitle, status, reason, listingURL, imagesStatusList)'
        )
        changes += 1
        continue
    
    # it bodyHTML
    if 'bodyHTML:  fmt.Sprintf("<div' in line and 'Aggiornamento stato annuncio' in line:
        if 'images_with_thumbs' not in line:
            lines[i] = line.replace(
                '<hr>',
                "<div style='margin-top:16px;'>{{images_with_thumbs}}</div><hr>"
            )
            changes += 1
        continue
    
    # Fallback send loop - expand return to include imagesWithThumbs replacement
    stripped = line.lstrip()
    if stripped.startswith('return s.sendEmailSMTP(to, fb.subject, fb.bodyPlain, fb.bodyHTML)'):
        indent = line[:len(line) - len(stripped)]
        new_lines = [
            indent + 'bodyHTML := fb.bodyHTML\n',
            indent + 'if imagesWithThumbs != "" {\n',
            indent + '\tbodyHTML = strings.ReplaceAll(bodyHTML, "{{images_with_thumbs}}", imagesWithThumbs)\n',
            indent + '}\n',
            indent + 'return s.sendEmailSMTP(to, fb.subject, fb.bodyPlain, bodyHTML)\n',
        ]
        lines[i:i+1] = new_lines
        changes += 1
        break  # Only one such line

with open(sys.argv[1], 'w') as f:
    f.writelines(lines)

print(f"Changes made: {changes}")
